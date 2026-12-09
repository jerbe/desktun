package core

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

func coreCommand(directory, path string) (*exec.Cmd, func(), error) {
	command := exec.Command(filepath.Join(directory, BinaryName()), "--config", path)
	return command, func() {}, nil
}

func lockParentThread() func() {
	runtime.LockOSThread()
	return runtime.UnlockOSThread
}

func parentDeathSignal(command *exec.Cmd) { command.SysProcAttr.Pdeathsig = syscall.SIGKILL }
