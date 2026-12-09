package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/jerbe/desktun/internal/branding"
	"github.com/jerbe/desktun/internal/model"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func windowsResources(targetArch string, desktop bool) ([]byte, error) {
	architecture := winres.Arch(targetArch)
	if architecture != winres.ArchAMD64 && architecture != winres.ArchARM64 {
		return nil, fmt.Errorf("不支持的 Windows 资源架构：%s", targetArch)
	}
	name := "desktun"
	identifier := branding.Identifier
	description := branding.Name + " · " + branding.Description
	descriptionEnglish := branding.Name + " · " + branding.DescriptionEnglish
	if !desktop {
		name += "-helper"
		identifier += "-helper"
		description = "DeskTun 权限助手"
		descriptionEnglish = "DeskTun privileged helper"
	}
	icon, err := winres.LoadICO(bytes.NewReader(branding.ICO()))
	if err != nil {
		return nil, err
	}
	resources := winres.ResourceSet{}
	if err = resources.SetIcon(winres.ID(3), icon); err != nil {
		return nil, err
	}
	info := version.Info{}
	for _, translation := range []struct {
		language    uint16
		description string
	}{{winres.LCIDDefault, descriptionEnglish}, {0x804, description}} {
		for key, value := range map[string]string{
			version.CompanyName: branding.Publisher, version.ProductName: branding.Name,
			version.FileDescription: translation.description, version.InternalName: name,
			version.OriginalFilename: name + ".exe",
		} {
			if err = info.Set(translation.language, key, value); err != nil {
				return nil, err
			}
		}
	}
	info.SetFileVersion(model.Version)
	info.SetProductVersion(model.Version)
	resources.SetVersionInfo(info)
	manifest := winres.AppManifest{
		Identity:    winres.AssemblyIdentity{Name: identifier, Version: info.ProductVersion},
		Description: descriptionEnglish, Compatibility: winres.Win10AndAbove,
		ExecutionLevel: winres.AsInvoker, LongPathAware: true,
	}
	if desktop {
		manifest.DPIAwareness = winres.DPIPerMonitorV2
	}
	resources.SetManifest(manifest)
	var buffer bytes.Buffer
	if err = resources.WriteObject(&buffer, architecture); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func prepareWindowsBuild(sourceRoot, directory, targetArch string) error {
	for _, name := range []string{"go.mod", "go.sum", "frontend/assets.go"} {
		if err := copyFile(filepath.Join(sourceRoot, name), filepath.Join(directory, name), 0644); err != nil {
			return err
		}
	}
	for _, name := range []string{"cmd", "internal", "frontend/dist"} {
		if err := copyTree(filepath.Join(sourceRoot, name), filepath.Join(directory, name)); err != nil {
			return err
		}
	}
	for _, component := range []struct {
		name    string
		desktop bool
	}{{"desktun", true}, {"desktun-helper", false}} {
		data, err := windowsResources(targetArch, component.desktop)
		if err != nil {
			return err
		}
		path := filepath.Join(directory, "cmd", component.name, "rsrc_windows_"+targetArch+".syso")
		if err = os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func renderProductMetadata(source, destination string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	metadata, err := template.New(filepath.Base(source)).Option("missingkey=error").Parse(string(data))
	if err != nil {
		return err
	}
	var buffer bytes.Buffer
	if err = metadata.Execute(&buffer, map[string]string{
		"Name": branding.Name, "Publisher": branding.Publisher, "Identifier": branding.Identifier,
		"Description": branding.Description, "DescriptionEnglish": branding.DescriptionEnglish, "Version": model.Version,
	}); err != nil {
		return err
	}
	return os.WriteFile(destination, buffer.Bytes(), 0644)
}
