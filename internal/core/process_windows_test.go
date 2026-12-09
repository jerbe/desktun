package core

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestJobOwner(testingContext *testing.T) {
	if os.Getenv("DESKTUN_JOB_TEST") != "owner" {
		return
	}
	if err := ContainChildren(); err != nil {
		testingContext.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestSupervisorChild$")
	command.Env = append(os.Environ(), "DESKTUN_SUPERVISOR_TEST=child")
	if err := command.Start(); err != nil {
		testingContext.Fatal(err)
	}
	fmt.Println(command.Process.Pid)
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestWindowsJobKillsCoreAfterHelperCrash(testingContext *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestJobOwner$")
	owner.Env = append(os.Environ(), "DESKTUN_JOB_TEST=owner")
	output, err := owner.StdoutPipe()
	if err != nil {
		testingContext.Fatal(err)
	}
	if err = owner.Start(); err != nil {
		testingContext.Fatal(err)
	}
	defer func() { _ = owner.Process.Kill(); _ = owner.Wait() }()
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() {
		testingContext.Fatal("job owner did not start a child")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(scanner.Text()))
	if err != nil {
		testingContext.Fatal(scanner.Text(), err)
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		testingContext.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if err = owner.Process.Kill(); err != nil {
		testingContext.Fatal(err)
	}
	result, err := windows.WaitForSingleObject(child, 5000)
	if err != nil || result != windows.WAIT_OBJECT_0 {
		testingContext.Fatal("orphan core survived helper termination", result, err)
	}
}
