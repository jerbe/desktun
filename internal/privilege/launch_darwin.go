package privilege

import (
	"os/exec"
	"strconv"
	"strings"
)

func launch(path, session, owner, token string) (<-chan error, error) {
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	arguments := []string{path, "--session", session, "--owner", owner, "--token", token}
	for index, value := range arguments {
		arguments[index] = quote(value)
	}
	script := "do shell script " + strconv.Quote(strings.Join(arguments, " ")+" </dev/null >/dev/null 2>&1 &") + " with administrator privileges"
	command := exec.Command("/usr/bin/osascript", "-e", script)
	if err := command.Start(); err != nil {
		return nil, err
	}
	go command.Wait()
	return nil, nil
}
