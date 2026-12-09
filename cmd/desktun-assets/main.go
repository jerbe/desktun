package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jerbe/desktun/internal/core"
)

var archives = map[string]string{
	"windows-amd64": "c5d46e9452f6c9cc7c15ab9158d6d6a0169ceecd6bca019ce476b49337d2be43",
	"windows-arm64": "74497771068da13f42921adfc540f2abb9ac822404582c8cbe34d30e8c0ea1f5",
	"darwin-amd64":  "6e654da8bab9ca1645862f0e251a69980e0966680713011feea7b1e5901b2a95",
	"darwin-arm64":  "7c5ebfe2ffb60ecf6e958cc5bbf3e06e74b8b33575ffbb4ba4f6f785a647f1ad",
	"linux-amd64":   "a612baa287a3b6de6221f74fd02b442a50888508227ecf51e1288a5ccbb77381",
	"linux-arm64":   "3931476c9cfa8fa236d23aeaf36767df0eb27cc11ecaab699faba57744450f49",
}

func fetch(address string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Get(address)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("下载失败：HTTP %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 100<<20))
}
func extract(data []byte, target, match string) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, entry := range archive.File {
		if !entry.FileInfo().IsDir() && (entry.Name == match || match == "core" && strings.HasPrefix(filepath.Base(entry.Name), "tun2socks")) {
			file, err := entry.Open()
			if err != nil {
				return err
			}
			buffer, err := io.ReadAll(io.LimitReader(file, 80<<20))
			file.Close()
			if err != nil {
				return err
			}
			return os.WriteFile(target, buffer, 0755)
		}
	}
	return fmt.Errorf("资源压缩包未包含 %s", match)
}
func execute() error {
	targetOS := flag.String("os", runtime.GOOS, "target OS")
	targetArch := flag.String("arch", runtime.GOARCH, "target architecture")
	output := flag.String("output", "resources/core", "output directory")
	fromSource := flag.Bool("source", false, "build the pinned core from the Go module instead of downloading a release binary")
	flag.Parse()
	target := *targetOS + "-" + *targetArch
	expected, ok := archives[target]
	if !ok {
		return fmt.Errorf("不支持的目标：%s", target)
	}
	if err := os.MkdirAll(*output, 0755); err != nil {
		return err
	}
	var data []byte
	var err error
	if !*fromSource {
		data, err = fetch("https://github.com/xjasonlyu/tun2socks/releases/download/v" + core.Version + "/tun2socks-" + target + ".zip")
		if err != nil {
			return fmt.Errorf("核心发布资源下载失败，可使用 --source 从固定版本源码构建")
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != expected {
			return fmt.Errorf("核心压缩包 SHA256 校验失败")
		}
	}
	if err = os.MkdirAll(*output, 0755); err != nil {
		return err
	}
	name := "tun2socks"
	if *targetOS == "windows" {
		name += ".exe"
	}
	if !*fromSource {
		err = extract(data, filepath.Join(*output, name), "core")
	}
	if err != nil {
		return err
	}
	if err = prepareCore(*output, name, *targetOS, *targetArch, *fromSource); err != nil {
		return err
	}
	manifest := core.Manifest{Version: core.Version, OS: *targetOS, Arch: *targetArch, Files: map[string]string{}}
	manifest.Files[name], err = core.Digest(filepath.Join(*output, name))
	if err != nil {
		return err
	}
	if *targetOS == "windows" {
		data, err = fetch("https://www.wintun.net/builds/wintun-0.14.1.zip")
		if err != nil {
			return err
		}
		wintunDigest := sha256.Sum256(data)
		if hex.EncodeToString(wintunDigest[:]) != "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51" {
			return fmt.Errorf("Wintun 压缩包 SHA256 校验失败")
		}
		if err = extract(data, filepath.Join(*output, "wintun.dll"), "wintun/bin/"+*targetArch+"/wintun.dll"); err != nil {
			return err
		}
		manifest.Files["wintun.dll"], err = core.Digest(filepath.Join(*output, "wintun.dll"))
		if err != nil {
			return err
		}
		if err = extract(data, filepath.Join(*output, "WINTUN-LICENSE.txt"), "wintun/LICENSE.txt"); err != nil {
			return err
		}
	}
	license, err := fetch("https://raw.githubusercontent.com/xjasonlyu/tun2socks/v" + core.Version + "/LICENSE")
	if err != nil {
		license, err = moduleLicense()
	}
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(*output, "TUN2SOCKS-LICENSE.txt"), license, 0644); err != nil {
		return err
	}
	encoded, _ := json.MarshalIndent(manifest, "", "  ")
	if err = os.WriteFile(filepath.Join(*output, "manifest.json"), encoded, 0644); err != nil {
		return err
	}
	fmt.Printf("已准备并校验 tun2socks %s（%s）至 %s\n", core.Version, target, *output)
	return nil
}

func prepareCore(output, name, targetOS, targetArch string, compile bool) error {
	directory, err := os.MkdirTemp("", "desktun-core-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	module := "module desktun-core-build\n\ngo 1.26.3\n\nrequire github.com/xjasonlyu/tun2socks/v2 v" + core.Version + "\n"
	if err = os.WriteFile(filepath.Join(directory, "go.mod"), []byte(module), 0600); err != nil {
		return err
	}
	absolute, err := filepath.Abs(filepath.Join(output, name))
	if err != nil {
		return err
	}
	environment := append(os.Environ(), "GOOS="+targetOS, "GOARCH="+targetArch, "CGO_ENABLED=0")
	if compile {
		command := exec.Command("go", "build", "-mod=mod", "-trimpath", "-ldflags=-s -w -X github.com/xjasonlyu/tun2socks/v2/internal/version.Version=v"+core.Version, "-o", absolute, "github.com/xjasonlyu/tun2socks/v2")
		command.Dir = directory
		command.Env = environment
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr
		if err = command.Run(); err != nil {
			return err
		}
	}
	command := exec.Command("go", "list", "-deps", "-mod=mod", "-json", "github.com/xjasonlyu/tun2socks/v2")
	command.Dir = directory
	command.Env = environment
	command.Stderr = os.Stderr
	data, err := command.Output()
	if err != nil {
		return err
	}
	return collectNotices(data, filepath.Join(output, "notices"))
}

func collectNotices(data []byte, output string) error {
	if err := os.MkdirAll(output, 0755); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	seen := map[string]bool{}
	summary := "tun2socks " + core.Version + " runtime dependencies\n\n"
	for {
		var item struct {
			Module *struct{ Path, Version, Dir string }
		}
		if err := decoder.Decode(&item); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		if item.Module == nil || seen[item.Module.Path] {
			continue
		}
		module := item.Module
		seen[module.Path] = true
		entries, err := os.ReadDir(module.Dir)
		if err != nil {
			return err
		}
		summary += module.Path + " " + module.Version + "\n"
		for _, entry := range entries {
			name := strings.ToUpper(entry.Name())
			if entry.IsDir() || !strings.HasPrefix(name, "LICENSE") && !strings.HasPrefix(name, "COPYING") && !strings.HasPrefix(name, "NOTICE") {
				continue
			}
			license, err := os.ReadFile(filepath.Join(module.Dir, entry.Name()))
			if err != nil {
				return err
			}
			target := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(module.Path) + "-" + entry.Name() + ".txt"
			if err = os.WriteFile(filepath.Join(output, target), license, 0644); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(output, "DEPENDENCIES.txt"), []byte(summary), 0644)
}
func moduleLicense() ([]byte, error) {
	command := exec.Command("go", "mod", "download", "-json", "github.com/xjasonlyu/tun2socks/v2@v"+core.Version)
	data, err := command.Output()
	if err != nil {
		return nil, err
	}
	var module struct{ Dir string }
	if err = json.Unmarshal(data, &module); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(module.Dir, "LICENSE"))
}

func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
