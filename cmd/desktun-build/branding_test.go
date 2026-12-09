package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/xml"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerbe/desktun/internal/branding"
	"github.com/jerbe/desktun/internal/model"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func TestWindowsBuildEmbedsProductResources(testingContext *testing.T) {
	if testing.Short() {
		testingContext.Skip("cross-compiles executable resource fixtures")
	}
	sourceRoot := testingContext.TempDir()
	for name, data := range map[string]string{
		"go.mod": "module example.com/desktun-branding-test\n\ngo 1.26.3\n",
		"go.sum": "", "cmd/desktun/main.go": "package main\nfunc main() {}\n",
		"cmd/desktun-helper/main.go":  "package main\nfunc main() {}\n",
		"internal/fixture/fixture.go": "package fixture\n",
		"frontend/assets.go":          "package frontend\n", "frontend/dist/index.html": "DeskTun",
	} {
		path := filepath.Join(sourceRoot, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			testingContext.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			testingContext.Fatal(err)
		}
	}
	for _, targetArch := range []string{"amd64", "arm64"} {
		testingContext.Run(targetArch, func(testingContext *testing.T) {
			directory := testingContext.TempDir()
			if err := prepareWindowsBuild(sourceRoot, directory, targetArch); err != nil {
				testingContext.Fatal(err)
			}
			for _, component := range []struct {
				name    string
				desktop bool
			}{{"desktun", true}, {"desktun-helper", false}} {
				testingContext.Run(component.name, func(testingContext *testing.T) {
					output := filepath.Join(testingContext.TempDir(), component.name+".exe")
					arguments := append(releaseBuildArgs("windows", component.desktop), "-o", output, "./cmd/"+component.name)
					command := exec.Command("go", arguments...)
					command.Dir = directory
					command.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+targetArch, "CGO_ENABLED=0", "GOWORK=off")
					if data, err := command.CombinedOutput(); err != nil {
						testingContext.Fatalf("cross-build failed: %v\n%s", err, data)
					}
					verifyWindowsProductResources(testingContext, output, targetArch, component.name, component.desktop)
				})
			}
		})
	}
	if err := filepath.WalkDir(sourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasSuffix(entry.Name(), ".syso") {
			testingContext.Errorf("resource generation modified the source tree: %s", path)
		}
		return nil
	}); err != nil {
		testingContext.Fatal(err)
	}
}

func verifyWindowsProductResources(testingContext *testing.T, path, targetArch, name string, desktop bool) {
	testingContext.Helper()
	executable, err := pe.Open(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer executable.Close()
	machine := uint16(pe.IMAGE_FILE_MACHINE_AMD64)
	if targetArch == "arm64" {
		machine = pe.IMAGE_FILE_MACHINE_ARM64
	}
	subsystem := uint16(pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	if desktop {
		subsystem = pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
	}
	header, valid := executable.OptionalHeader.(*pe.OptionalHeader64)
	if !valid || header.Subsystem != subsystem || executable.Machine != machine || executable.Section(".rsrc") == nil {
		testingContext.Fatal("resource generation changed the target architecture or subsystem")
	}
	file, err := os.Open(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer file.Close()
	resources, err := winres.LoadFromEXE(file)
	if err != nil {
		testingContext.Fatal(err)
	}
	icon, err := resources.GetIcon(winres.ID(3))
	if err != nil {
		testingContext.Fatal(err)
	}
	var iconData bytes.Buffer
	if err = icon.SaveICO(&iconData); err != nil {
		testingContext.Fatal(err)
	}
	if binary.LittleEndian.Uint16(iconData.Bytes()[4:6]) != 6 {
		testingContext.Fatal("executable is missing desktop icon resolutions")
	}
	resources.WalkType(winres.RT_ICON, func(_ winres.Identifier, _ uint16, data []byte) bool {
		configuration, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || !bytes.Equal(data, branding.PNG(configuration.Width)) {
			testingContext.Errorf("embedded icon differs from the product icon: %v", err)
		}
		return true
	})
	for _, language := range []uint16{winres.LCIDDefault, 0x804} {
		info, err := version.FromBytes(resources.Get(winres.RT_VERSION, winres.ID(1), language))
		if err != nil {
			testingContext.Fatal(err)
		}
		table := info.Table()[language]
		for key, wanted := range map[string]string{
			version.CompanyName: branding.Publisher, version.ProductName: branding.Name,
			version.InternalName: name, version.OriginalFilename: name + ".exe",
			version.FileVersion: model.Version, version.ProductVersion: model.Version,
		} {
			if table == nil || (*table)[key] != wanted {
				testingContext.Errorf("incorrect %s in resource language %x", key, language)
			}
		}
		if table != nil && !strings.Contains((*table)[version.FileDescription], branding.Name) {
			testingContext.Error("file description must identify the product")
		}
	}
	manifest, err := winres.AppManifestFromXML(resources.Get(winres.RT_MANIFEST, winres.ID(1), winres.LCIDDefault))
	if err != nil || manifest.ExecutionLevel != winres.AsInvoker || manifest.UIAccess || manifest.AutoElevate {
		testingContext.Fatalf("branding must not require elevation: %v", err)
	}
	if desktop && manifest.DPIAwareness != winres.DPIPerMonitorV2 {
		testingContext.Fatal("GUI manifest must support per-monitor DPI")
	}
}

func TestWindowsResourcesRejectUnsupportedArchitecture(testingContext *testing.T) {
	for _, targetArch := range []string{"386", "arm", ""} {
		if _, err := windowsResources(targetArch, true); err == nil {
			testingContext.Errorf("accepted unsupported architecture %q", targetArch)
		}
	}
}

func TestProductMetadataTemplates(testingContext *testing.T) {
	for _, name := range []string{"macos/Info.plist", "linux/desktun.desktop"} {
		testingContext.Run(name, func(testingContext *testing.T) {
			output := filepath.Join(testingContext.TempDir(), filepath.Base(name))
			if err := renderProductMetadata(filepath.Join("../../build", name), output); err != nil {
				testingContext.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				testingContext.Fatal(err)
			}
			if bytes.Contains(data, []byte("{{")) || !bytes.Contains(data, []byte(model.Version)) || !bytes.Contains(data, []byte(branding.Name)) {
				testingContext.Fatal("unresolved or missing product metadata")
			}
			if strings.HasSuffix(name, ".plist") {
				decoder := xml.NewDecoder(bytes.NewReader(data))
				for {
					if _, err := decoder.Token(); err == io.EOF {
						break
					} else if err != nil {
						testingContext.Fatalf("invalid plist XML: %v", err)
					}
				}
			} else if !bytes.Contains(data, []byte("X-DeskTun-Version="+model.Version)) {
				testingContext.Fatal("missing desktop entry product version")
			}
		})
	}
}
