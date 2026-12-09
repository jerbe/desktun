package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/jerbe/desktun/internal/core"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/portable"
)

type distributionPlan struct {
	installer bool
	archive   bool
	portable  bool
}

func archiveName(target string) string {
	return "DeskTun-" + model.Version + "-" + target + ".zip"
}

const checksumFile = "SHA256SUMS"

func windowsArtifacts(target string, plan distributionPlan) []string {
	var artifacts []string
	if plan.installer {
		artifacts = append(artifacts, strings.TrimSuffix(archiveName(target), ".zip")+"-setup.exe")
	}
	if plan.portable || plan.archive {
		artifacts = append(artifacts, archiveName(target))
	}
	return artifacts
}

func encodeChecksums(checksums map[string]string) []byte {
	lines := slices.Sorted(maps.Keys(checksums))
	for index, name := range lines {
		lines[index] = checksums[name] + "  " + name + "\n"
	}
	return []byte(strings.Join(lines, ""))
}

func parseChecksums(data []byte) (map[string]string, error) {
	checksums := map[string]string{}
	for index, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" {
			continue
		}
		hash, name, found := strings.Cut(line, "  ")
		decoded, err := hex.DecodeString(hash)
		if !found || err != nil || len(decoded) != 32 || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") {
			return nil, fmt.Errorf("%s 第 %d 行无效", checksumFile, index+1)
		}
		if _, exists := checksums[name]; exists {
			return nil, fmt.Errorf("%s 含有重复条目：%s", checksumFile, name)
		}
		checksums[name] = strings.ToLower(hash)
	}
	return checksums, nil
}

func publishWindowsArtifacts(directory, staging, target string, plan distributionPlan) (result error) {
	lock := flock.New(filepath.Join(directory, ".publish.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Close()

	manifest := filepath.Join(directory, checksumFile)
	if info, err := os.Lstat(manifest); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("校验清单不是普通文件：%s", manifest)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	oldData, err := os.ReadFile(manifest)
	hadManifest := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	remaining, err := parseChecksums(oldData)
	if err != nil {
		return err
	}
	checksums := maps.Clone(remaining)
	artifacts := windowsArtifacts(target, plan)
	for _, name := range artifacts {
		path := filepath.Join(staging, name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("待发布产物必须是非空普通文件：%s", path)
		}
		digest, err := core.Digest(path)
		if err != nil {
			return err
		}
		checksums[name] = digest
		delete(remaining, name)
	}

	backup := filepath.Join(staging, "previous")
	if err := os.Mkdir(backup, 0700); err != nil {
		return err
	}
	if hadManifest {
		if err := os.WriteFile(filepath.Join(backup, checksumFile), oldData, 0644); err != nil {
			return err
		}
	}
	previous := make(map[string]bool, len(artifacts))
	for _, name := range artifacts {
		path := filepath.Join(directory, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("发布目标不是普通文件：%s", path)
		}
		if err := copyFile(path, filepath.Join(backup, name), 0644); err != nil {
			return err
		}
		previous[name] = true
	}

	pendingManifest := filepath.Join(staging, "SHA256SUMS.pending")
	finalManifest := filepath.Join(staging, checksumFile)
	if err := os.WriteFile(pendingManifest, encodeChecksums(remaining), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(finalManifest, encodeChecksums(checksums), 0644); err != nil {
		return err
	}
	if err := os.Rename(pendingManifest, manifest); err != nil {
		return err
	}
	var replaced []string
	defer func() {
		if result == nil {
			return
		}
		var rollback error
		for _, name := range replaced {
			path := filepath.Join(directory, name)
			if previous[name] {
				rollback = errors.Join(rollback, os.Rename(filepath.Join(backup, name), path))
			} else {
				rollback = errors.Join(rollback, os.Remove(path))
			}
		}
		if rollback == nil {
			if hadManifest {
				rollback = os.Rename(filepath.Join(backup, checksumFile), manifest)
			} else {
				rollback = os.Remove(manifest)
			}
		}
		if rollback != nil {
			result = errors.Join(result, fmt.Errorf("无法还原先前的发布文件：%w", rollback))
		}
	}()
	for _, name := range artifacts {
		if err := os.Rename(filepath.Join(staging, name), filepath.Join(directory, name)); err != nil {
			return err
		}
		replaced = append(replaced, name)
	}
	return os.Rename(finalManifest, manifest)
}

func planDistribution(targetOS, format string, legacyInstaller bool) (distributionPlan, error) {
	switch format {
	case "":
		if targetOS == "windows" {
			return distributionPlan{portable: !legacyInstaller, installer: legacyInstaller}, nil
		}
		return distributionPlan{archive: true, installer: legacyInstaller}, nil
	case "installer":
		return distributionPlan{installer: true}, nil
	case "portable", "both":
		if targetOS != "windows" {
			return distributionPlan{}, errors.New("portable/both 目前仅支持 Windows；macOS/Linux ZIP 仍需安装助手")
		}
		if format == "portable" && legacyInstaller {
			return distributionPlan{}, errors.New("--format portable 不能与 --installer 同时使用，请选择 --format both")
		}
		return distributionPlan{portable: true, installer: format == "both"}, nil
	default:
		return distributionPlan{}, fmt.Errorf("无效的 --format %q，可选 installer、portable、both", format)
	}
}

func desktopBuildArgs(targetOS, mode string) []string {
	arguments := releaseBuildArgs(targetOS, true)
	if mode == "portable" {
		arguments[len(arguments)-1] += " -X github.com/jerbe/desktun/internal/distribution.Mode=portable"
	}
	return arguments
}

func buildDesktop(directory string, environment []string, targetOS, mode, output string) error {
	arguments := append(desktopBuildArgs(targetOS, mode), "-o", output, "./cmd/desktun")
	return run(directory, environment, "go", arguments...)
}

func writeBuildMetadata(directory, target, mode string) error {
	metadata := map[string]any{"version": model.Version, "core": core.Version, "target": target, "distribution": mode, "built": time.Now().UTC()}
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, "build.json"), data, 0644)
}

func preparePortableBuild(buildDirectory, payloadDirectory, targetArch string) error {
	data, err := portable.Create(payloadDirectory, targetArch)
	if err != nil {
		return err
	}
	if _, err := portable.Decode(data, targetArch); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(buildDirectory, "internal", "portable", "payload.json"), data, 0644)
}
