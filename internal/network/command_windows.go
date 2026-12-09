package network

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
)

func hideCommand(command *exec.Cmd) { command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func systemDirectory() string       { directory, _ := windows.GetSystemDirectory(); return directory }
