package core

import (
	"os"
	"os/exec"
)

func coreCommand(directory, path string) (*exec.Cmd, func(), error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	command := exec.Command(executable, "--core-supervisor", path)
	input, err := command.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	return command, func() { _ = input.Close() }, nil
}

func lockParentThread() func()            { return func() {} }
func parentDeathSignal(command *exec.Cmd) {}
