package core

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jerbe/desktun/internal/secure"
)

func Supervise(path string) error {
	if runtime.GOOS != "darwin" || !secure.Elevated() {
		return errors.New("核心守护模式仅供已授权的 macOS 助手使用")
	}
	directory, err := secure.StateDirectory()
	if err != nil {
		return err
	}
	if filepath.Dir(path) != directory || !strings.HasPrefix(filepath.Base(path), "core-") || filepath.Ext(path) != ".json" {
		return errors.New("核心守护配置路径无效")
	}
	if err = secure.CheckInstall(path); err != nil {
		return err
	}
	if err = Verify(Directory(), true); err != nil {
		return err
	}
	defer os.Remove(path)
	command := exec.Command(filepath.Join(Directory(), BinaryName()), "--config", path)
	command.Dir = Directory()
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return superviseCommand(command, os.Stdin)
}

func superviseCommand(command *exec.Cmd, lifetime io.Reader) error {
	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	closed := make(chan struct{})
	go func() {
		buffer := make([]byte, 1)
		_, _ = lifetime.Read(buffer)
		close(closed)
	}()
	select {
	case err := <-done:
		return err
	case <-closed:
		_ = command.Process.Kill()
		<-done
		return errors.New("权限助手已退出，核心已停止")
	}
}

func CleanupState(directory string) error {
	paths, err := filepath.Glob(filepath.Join(directory, "core-*.json"))
	if err != nil {
		return err
	}
	var failures []error
	for _, path := range paths {
		if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
