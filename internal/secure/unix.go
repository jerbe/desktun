//go:build linux || darwin

package secure

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func Owner() (string, error)     { return strconv.Itoa(os.Getuid()), nil }
func Elevated() bool             { return os.Geteuid() == 0 }
func UserOnly(path string) error { return os.Chmod(path, 0600) }
func CheckToken(path, owner string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	status, ok := info.Sys().(*syscall.Stat_t)
	if !ok || strconv.FormatUint(uint64(status.Uid), 10) != owner || info.Mode().Perm()&0077 != 0 {
		return errors.New("令牌所有者或权限不安全")
	}
	return nil
}
func CheckInstall(path string) error {
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		status, ok := info.Sys().(*syscall.Stat_t)
		if !ok || status.Uid != 0 || info.Mode().Perm()&0022 != 0 || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("权限助手及核心须位于 root 拥有且普通用户不可写的安装目录")
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return nil
}
func StateDirectory() (string, error) {
	path := "/var/lib/desktun"
	if _, err := os.Stat("/Library/Application Support"); err == nil {
		path = "/Library/Application Support/DeskTun"
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return "", err
	}
	if err := CheckInstall(path); err != nil {
		return "", err
	}
	return path, nil
}
