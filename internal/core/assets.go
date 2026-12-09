package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jerbe/desktun/internal/secure"
)

const Version = "2.7.0"

type Manifest struct {
	Version string            `json:"version"`
	OS      string            `json:"os"`
	Arch    string            `json:"arch"`
	Files   map[string]string `json:"files"`
}

func Directory() string {
	if runtime.GOOS == "darwin" {
		return "/Library/Application Support/DeskTun/core"
	}
	directory, _ := secure.InstallDirectory()
	return filepath.Join(directory, "core")
}
func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "tun2socks.exe"
	}
	return "tun2socks"
}
func Digest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func Verify(directory string, privileged bool) error {
	return verifyTarget(directory, runtime.GOOS, runtime.GOARCH, privileged)
}

func VerifyTarget(directory, targetOS, targetArch string) error {
	return verifyTarget(directory, targetOS, targetArch, false)
}

func verifyTarget(directory, targetOS, targetArch string, privileged bool) error {
	path := filepath.Join(directory, "manifest.json")
	if privileged {
		if err := secure.CheckInstall(path); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("核心资源未安装，请运行资源下载与构建脚本或重新安装 DeskTun")
	}
	var manifest Manifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	if manifest.Version != Version || manifest.OS != targetOS || manifest.Arch != targetArch {
		return errors.New("核心资源版本或架构不匹配")
	}
	name := "tun2socks"
	if targetOS == "windows" {
		name += ".exe"
	}
	required := []string{name}
	if targetOS == "windows" {
		required = append(required, "wintun.dll")
	}
	for _, name := range required {
		expected := manifest.Files[name]
		if len(expected) != 64 {
			return fmt.Errorf("缺少 %s 的资源校验信息", name)
		}
		path := filepath.Join(directory, name)
		if privileged {
			if err = secure.CheckInstall(path); err != nil {
				return err
			}
		}
		actual, err := Digest(path)
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("%s 校验失败，请重新安装", name)
		}
	}
	return nil
}
