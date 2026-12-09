package privilege

import (
	"os/exec"
)

func launch(path, session, owner, token string) (<-chan error, error) {
	command := exec.Command("/usr/bin/pkexec", path, "--session", session, "--owner", owner, "--token", token)
	if err := command.Start(); err != nil {
		return nil, err
	}
	go command.Wait()
	return nil, nil
}
