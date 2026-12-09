package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/portable"
)

func TestWindowsArchiveNameOmitsDistributionSuffix(testingContext *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		target := "windows-" + arch
		wanted := "DeskTun-" + model.Version + "-" + target + ".zip"
		if actual := archiveName(target); actual != wanted {
			testingContext.Fatalf("unexpected archive name: got %q, want %q", actual, wanted)
		}
	}
}

func TestWindowsBuildRefreshesOnlyGeneratedChecksums(testingContext *testing.T) {
	directory := testingContext.TempDir()
	target := "windows-amd64"
	zipName := archiveName(target)
	setupName := strings.TrimSuffix(zipName, ".zip") + "-setup.exe"
	checksumPath := filepath.Join(directory, "SHA256SUMS")
	existingLine := strings.Repeat("a", 64) + "  DeskTun-0.1.0-darwin-amd64.zip"
	oldSetupHash := strings.Repeat("b", 64)
	oldZipHash := strings.Repeat("c", 64)
	if err := os.WriteFile(checksumPath, []byte(existingLine+"\n"+oldZipHash+"  "+zipName+"\n"+oldSetupHash+"  "+setupName+"\n"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	for _, plan := range []distributionPlan{{portable: true}, {portable: true, installer: true}} {
		staging := testingContext.TempDir()
		for _, name := range windowsArtifacts(target, plan) {
			if err := os.WriteFile(filepath.Join(staging, name), []byte("staged "+name), 0600); err != nil {
				testingContext.Fatal(err)
			}
		}
		if err := publishWindowsArtifacts(directory, staging, target, plan); err != nil {
			testingContext.Fatal(err)
		}
		zipHash, err := core.Digest(filepath.Join(directory, zipName))
		if err != nil {
			testingContext.Fatal(err)
		}
		setupHash := oldSetupHash
		if plan.installer {
			setupHash, err = core.Digest(filepath.Join(directory, setupName))
			if err != nil {
				testingContext.Fatal(err)
			}
		}
		data, err := os.ReadFile(checksumPath)
		want := existingLine + "\n" + setupHash + "  " + setupName + "\n" + zipHash + "  " + zipName + "\n"
		if err != nil || string(data) != want {
			testingContext.Fatalf("unexpected checksums: %q %v", data, err)
		}
	}
}

func TestMissingPortableArchiveDoesNotPublishNewSetup(testingContext *testing.T) {
	directory, staging := testingContext.TempDir(), testingContext.TempDir()
	target := "windows-amd64"
	plan := distributionPlan{installer: true, portable: true}
	artifacts := windowsArtifacts(target, plan)
	oldFiles := map[string]string{
		artifacts[0]: "previous installer",
		artifacts[1]: "previous archive",
		checksumFile: strings.Repeat("a", 64) + "  " + artifacts[0] + "\n",
	}
	for name, content := range oldFiles {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, artifacts[0]), []byte("new installer"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	if err := publishWindowsArtifacts(directory, staging, target, plan); err == nil {
		testingContext.Fatal("published incomplete build")
	}
	for name, expected := range oldFiles {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil || string(data) != expected {
			testingContext.Fatalf("%s changed when the staged build failed: %q %v", name, data, err)
		}
	}
}

func TestPublishRejectsMalformedManifestWithoutChangingArtifacts(testingContext *testing.T) {
	directory, staging := testingContext.TempDir(), testingContext.TempDir()
	target := "windows-amd64"
	archive := archiveName(target)
	manifest := filepath.Join(directory, checksumFile)
	previous := strings.Repeat("a", 64) + "  " + archive + "\n" + strings.Repeat("c", 64) + "  " + archive + "\n"
	for path, content := range map[string]string{manifest: previous, filepath.Join(directory, archive): "old package", filepath.Join(staging, archive): "new package"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	if err := publishWindowsArtifacts(directory, staging, target, distributionPlan{portable: true}); err == nil || !strings.Contains(err.Error(), "重复条目") {
		testingContext.Fatalf("expected duplicate checksum to be rejected: %v", err)
	}
	for path, expected := range map[string]string{manifest: previous, filepath.Join(directory, archive): "old package"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != expected {
			testingContext.Fatalf("previous release changed at %s: %q %v", path, data, err)
		}
	}
}

func TestDistributionSelection(testingContext *testing.T) {
	for _, fixture := range []struct {
		name, target, format string
		legacy, invalid      bool
		expected             distributionPlan
	}{
		{name: "Windows default is portable", target: "windows", expected: distributionPlan{portable: true}},
		{name: "Windows installer alias", target: "windows", legacy: true, expected: distributionPlan{installer: true}},
		{name: "non-Windows resource archive", target: "linux", expected: distributionPlan{archive: true}},
		{name: "installer", target: "windows", format: "installer", expected: distributionPlan{installer: true}},
		{name: "portable", target: "windows", format: "portable", expected: distributionPlan{portable: true}},
		{name: "both", target: "windows", format: "both", expected: distributionPlan{installer: true, portable: true}},
		{name: "linux installer", target: "linux", format: "installer", expected: distributionPlan{installer: true}},
		{name: "not a Linux portable", target: "linux", format: "portable", invalid: true},
		{name: "conflicting flags", target: "windows", format: "portable", legacy: true, invalid: true},
		{name: "invalid format", target: "windows", format: "unknown", invalid: true},
	} {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			actual, err := planDistribution(fixture.target, fixture.format, fixture.legacy)
			if (err != nil) != fixture.invalid || !fixture.invalid && actual != fixture.expected {
				testingContext.Fatalf("unexpected packaging plan %+v: %v", actual, err)
			}
		})
	}
}

func TestPortableModeIsLinkedOnlyIntoPortableDesktop(testingContext *testing.T) {
	for _, mode := range []string{"installed", "portable"} {
		arguments := strings.Join(desktopBuildArgs("windows", mode), " ")
		if strings.Contains(arguments, "distribution.Mode=portable") != (mode == "portable") {
			testingContext.Fatalf("wrong runtime mode in %s build: %s", mode, arguments)
		}
		for _, required := range []string{"-trimpath", "-s -w", "-H=windowsgui", "production,purego,gtk3"} {
			if !strings.Contains(arguments, required) {
				testingContext.Fatalf("missing release optimization %q: %s", required, arguments)
			}
		}
	}
}

func TestPortableBuildPinsPayloadInTemporaryModule(testingContext *testing.T) {
	root := testingContext.TempDir()
	for _, name := range []string{"desktun-helper.exe", "core/manifest.json", "core/tun2socks.exe", "core/wintun.dll"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			testingContext.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	module := testingContext.TempDir()
	if err := os.MkdirAll(filepath.Join(module, "internal", "portable"), 0700); err != nil {
		testingContext.Fatal(err)
	}
	if err := preparePortableBuild(module, root, "amd64"); err != nil {
		testingContext.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(module, "internal", "portable", "payload.json"))
	if err != nil {
		testingContext.Fatal(err)
	}
	payload, err := portable.Decode(data, "amd64")
	if err != nil {
		testingContext.Fatal(err)
	}
	if err := payload.Verify(root, false); err != nil {
		testingContext.Fatal(err)
	}
}
