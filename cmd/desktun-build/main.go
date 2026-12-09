package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jerbe/desktun/internal/branding"
	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/model"
)

func run(directory string, environment []string, name string, args ...string) error {
	command := exec.Command(name, args...)
	command.Dir = directory
	command.Env = append(os.Environ(), environment...)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func releaseBuildArgs(targetOS string, desktop bool) []string {
	arguments := []string{"build", "-trimpath"}
	linker := "-s -w"
	if desktop {
		arguments = append(arguments, "-tags", "production,purego,gtk3")
		if targetOS == "windows" {
			linker += " -H=windowsgui"
		}
	}
	return append(arguments, "-ldflags", linker)
}

func copyFile(source, destination string, mode fs.FileMode) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	return os.WriteFile(destination, data, mode)
}
func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("构建输入不能包含符号链接")
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, filepath.Join(destination, relative), info.Mode().Perm())
	})
}
func archive(directory, destination string) error {
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)
	err = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		header.Method = zip.Deflate
		mode := fs.FileMode(0644)
		name := entry.Name()
		if name == "desktun" || name == "desktun-helper" || name == "tun2socks" || strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".exe") {
			mode = 0755
		}
		header.SetMode(mode)
		target, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		defer source.Close()
		_, err = io.Copy(target, source)
		return err
	})
	closeErr := writer.Close()
	fileErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return fileErr
}

func notices(output string) error {
	command := exec.Command("go", "list", "-m", "-json", "all")
	data, err := command.Output()
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	summary := "DeskTun build dependencies\n\n"
	for {
		var module struct{ Path, Version, Dir string }
		if err = decoder.Decode(&module); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		if module.Dir == "" || module.Version == "" {
			continue
		}
		summary += module.Path + " " + module.Version + "\n"
		entries, _ := os.ReadDir(module.Dir)
		for _, entry := range entries {
			name := strings.ToUpper(entry.Name())
			if entry.IsDir() || !strings.HasPrefix(name, "LICENSE") && !strings.HasPrefix(name, "COPYING") && !strings.HasPrefix(name, "NOTICE") {
				continue
			}
			target := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(module.Path) + "-" + entry.Name() + ".txt"
			if err = copyFile(filepath.Join(module.Dir, entry.Name()), filepath.Join(output, target), 0644); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"vue", "@vue/reactivity", "@vue/runtime-core", "@vue/runtime-dom", "@vue/shared", "@wailsio/runtime"} {
		for _, license := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt"} {
			source := filepath.Join("frontend/node_modules", name, license)
			if _, err = os.Stat(source); err == nil {
				target := "frontend-" + strings.ReplaceAll(name, "/", "_") + ".txt"
				if err = copyFile(source, filepath.Join(output, target), 0644); err != nil {
					return err
				}
				summary += "frontend " + name + "\n"
				break
			}
		}
	}
	if err = os.MkdirAll(output, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(output, "DEPENDENCIES.txt"), []byte(summary), 0644)
}

func execute() error {
	target := flag.String("target", runtime.GOOS+"-"+runtime.GOARCH, "target OS-architecture")
	source := flag.Bool("source", true, "build pinned core from source")
	skipFrontend := flag.Bool("skip-frontend", false, "reuse the built frontend")
	installer := flag.Bool("installer", false, "build a native installer on its matching OS")
	format := flag.String("format", "", "distribution: installer, portable or both (portable/both: Windows)")
	reuseCore := flag.String("core", "", "reuse a previously verified core resource directory")
	flag.Parse()
	parts := strings.Split(*target, "-")
	if len(parts) != 2 {
		return errors.New("target 应为 OS-architecture")
	}
	targetOS, targetArch := parts[0], parts[1]
	if targetOS != "windows" && targetOS != "linux" && targetOS != "darwin" {
		return errors.New("平台不受支持")
	}
	if targetArch != "amd64" && targetArch != "arm64" {
		return errors.New("架构不受支持")
	}
	plan, err := planDistribution(targetOS, *format, *installer)
	if err != nil {
		return err
	}
	if plan.installer && runtime.GOOS != targetOS {
		return errors.New("原生安装包需要在对应系统构建；请使用 --format portable 交叉构建 Windows 绿色包")
	}
	npm := "npm"
	if runtime.GOOS == "windows" {
		npm = "npm.cmd"
	}
	if !*skipFrontend {
		if err := run("frontend", nil, npm, "ci", "--no-audit", "--no-fund"); err != nil {
			return err
		}
		if err := run("frontend", nil, npm, "run", "build"); err != nil {
			return err
		}
	}
	root, err := filepath.Abs("dist")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return err
	}
	output := root
	preserveOutput := false
	if targetOS == "windows" {
		output, err = os.MkdirTemp(root, ".publish-windows-")
		if err != nil {
			return err
		}
		defer func() {
			if !preserveOutput {
				os.RemoveAll(output)
			}
		}()
	}
	directory, err := os.MkdirTemp(root, ".build-"+*target+"-")
	if err != nil {
		return err
	}
	defer func() {
		relative, failure := filepath.Rel(root, directory)
		if failure == nil && relative != "." && !strings.HasPrefix(relative, "..") {
			os.RemoveAll(directory)
		}
	}()
	environment := []string{"GOOS=" + targetOS, "GOARCH=" + targetArch, "CGO_ENABLED=0"}
	buildDirectory := ""
	if targetOS == "windows" {
		buildDirectory, err = os.MkdirTemp("", "desktun-windows-build-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(buildDirectory)
		if err = prepareWindowsBuild(".", buildDirectory, targetArch); err != nil {
			return err
		}
		environment = append(environment, "GOWORK=off")
	}
	extension := ""
	if targetOS == "windows" {
		extension = ".exe"
	}
	appDirectory := directory
	if targetOS == "darwin" {
		appDirectory = filepath.Join(directory, "DeskTun.app/Contents/MacOS")
	}
	if err = os.MkdirAll(appDirectory, 0755); err != nil {
		return err
	}
	helperDirectory := appDirectory
	if targetOS == "darwin" {
		helperDirectory = filepath.Join(directory, "helpers")
	}
	if err = os.MkdirAll(helperDirectory, 0755); err != nil {
		return err
	}
	helperArguments := append(releaseBuildArgs(targetOS, false), "-o", filepath.Join(helperDirectory, "desktun-helper"+extension), "./cmd/desktun-helper")
	if err = run(buildDirectory, environment, "go", helperArguments...); err != nil {
		return err
	}
	coreDirectory := filepath.Join(directory, "core")
	if *reuseCore != "" {
		if err = copyTree(*reuseCore, coreDirectory); err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(coreDirectory, "manifest.json"))
		if err != nil {
			return err
		}
		var manifest core.Manifest
		if err = json.Unmarshal(data, &manifest); err != nil {
			return err
		}
		if manifest.OS != targetOS || manifest.Arch != targetArch || manifest.Version != core.Version {
			return errors.New("复用核心的平台、架构或版本不符")
		}
	} else {
		arguments := []string{"run", "./cmd/desktun-assets", "--os", targetOS, "--arch", targetArch, "--output", coreDirectory}
		if *source {
			arguments = append(arguments, "--source")
		}
		if err = run("", nil, "go", arguments...); err != nil {
			return err
		}
	}
	if err = notices(filepath.Join(directory, "notices")); err != nil {
		return err
	}
	if err = core.VerifyTarget(coreDirectory, targetOS, targetArch); err != nil {
		return err
	}
	if plan.archive || plan.installer {
		if err = buildDesktop(buildDirectory, environment, targetOS, "installed", filepath.Join(appDirectory, "desktun"+extension)); err != nil {
			return err
		}
	}
	if err = copyFile("README.md", filepath.Join(directory, "README.md"), 0644); err != nil {
		return err
	}
	if err = copyFile("docs/user-guide.md", filepath.Join(directory, "USER-GUIDE.md"), 0644); err != nil {
		return err
	}
	if err = copyTree("docs", filepath.Join(directory, "docs")); err != nil {
		return err
	}
	switch targetOS {
	case "windows":
		if err = os.WriteFile(filepath.Join(directory, "DeskTun.ico"), branding.ICO(), 0644); err != nil {
			return err
		}
	case "linux":
		if err = os.WriteFile(filepath.Join(directory, "desktun.png"), branding.PNG(256), 0644); err != nil {
			return err
		}
		if err = copyFile("build/linux/install.sh", filepath.Join(directory, "install.sh"), 0755); err != nil {
			return err
		}
		if err = renderProductMetadata("build/linux/desktun.desktop", filepath.Join(directory, "desktun.desktop")); err != nil {
			return err
		}
		if err = copyFile("build/linux/com.jerbe.desktun.policy", filepath.Join(directory, "com.jerbe.desktun.policy"), 0644); err != nil {
			return err
		}
	case "darwin":
		resources := filepath.Join(directory, "DeskTun.app/Contents/Resources")
		if err = os.MkdirAll(resources, 0755); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(resources, "DeskTun.icns"), branding.ICNS(), 0644); err != nil {
			return err
		}
		if err = renderProductMetadata("build/macos/Info.plist", filepath.Join(directory, "DeskTun.app/Contents/Info.plist")); err != nil {
			return err
		}
		if err = copyFile("build/macos/install.sh", filepath.Join(directory, "install.sh"), 0755); err != nil {
			return err
		}
	}
	if err = writeBuildMetadata(directory, *target, "installed"); err != nil {
		return err
	}
	if plan.installer {
		if err = nativeInstaller(directory, output, targetOS, targetArch); err != nil {
			return err
		}
	}
	if plan.archive {
		archivePath := filepath.Join(output, archiveName(*target))
		if err = archive(directory, archivePath); err != nil {
			return err
		}
		fmt.Println("已生成：", archivePath)
	}
	if plan.portable {
		portableDirectory := directory
		if plan.archive || plan.installer {
			portableDirectory, err = os.MkdirTemp(root, ".build-portable-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(portableDirectory)
			if err = copyTree(directory, portableDirectory); err != nil {
				return err
			}
		}
		if err = os.Remove(filepath.Join(portableDirectory, "install.ps1")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err = preparePortableBuild(buildDirectory, portableDirectory, targetArch); err != nil {
			return err
		}
		if err = buildDesktop(buildDirectory, environment, targetOS, "portable", filepath.Join(portableDirectory, "desktun.exe")); err != nil {
			return err
		}
		if err = writeBuildMetadata(portableDirectory, *target, "portable"); err != nil {
			return err
		}
		archivePath := filepath.Join(output, archiveName(*target))
		if err = archive(portableDirectory, archivePath); err != nil {
			return err
		}
	}
	if targetOS == "windows" {
		if err := publishWindowsArtifacts(root, output, *target, plan); err != nil {
			preserveOutput = true
			return fmt.Errorf("发布未完成，暂存目录已保留（%s）：%w", output, err)
		}
		for _, name := range windowsArtifacts(*target, plan) {
			fmt.Println("已生成：", filepath.Join(root, name))
		}
	}
	return nil
}

func nativeInstaller(directory, output, targetOS, targetArch string) error {
	switch targetOS {
	case "windows":
		compiler := os.Getenv("ISCC")
		if compiler == "" {
			for _, candidate := range []string{`C:\Program Files\Inno Setup 7\ISCC.exe`, `C:\Program Files (x86)\Inno Setup 6\ISCC.exe`, `C:\Program Files (x86)\Inno Setup 7\ISCC.exe`} {
				if _, err := os.Stat(candidate); err == nil {
					compiler = candidate
					break
				}
			}
		}
		if compiler == "" {
			return errors.New("未找到 Inno Setup 编译器，请设置 ISCC 环境变量")
		}
		return run("", nil, compiler, "/DSourceDir="+directory, "/DOutputDir="+output, "/DAppVersion="+model.Version, "/DTargetArch="+targetArch, "build/windows/installer.iss")
	case "linux":
		return run("", nil, "bash", "build/linux/package.sh", directory, output, model.Version, targetArch)
	case "darwin":
		return run("", nil, "bash", "build/macos/package.sh", directory, output, model.Version, targetArch)
	}
	return nil
}
func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
