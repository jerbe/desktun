package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLinuxParentProcess(testingContext *testing.T) {
	if os.Getenv("DESKTUN_PARENT_TEST") != "owner" {
		return
	}
	unlock := lockParentThread()
	defer unlock()
	command := exec.Command(os.Args[0], "-test.run=^TestSupervisorChild$")
	command.Env = append(os.Environ(), "DESKTUN_SUPERVISOR_TEST=child")
	configureProcess(command)
	if err := command.Start(); err != nil {
		testingContext.Fatal(err)
	}
	fmt.Println(command.Process.Pid)
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestLinuxParentDeathKillsCore(testingContext *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLinuxParentProcess$")
	owner.Env = append(os.Environ(), "DESKTUN_PARENT_TEST=owner")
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
		testingContext.Fatal("parent did not start child")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(scanner.Text()))
	if err != nil {
		testingContext.Fatal(scanner.Text(), err)
	}
	descriptor, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer unix.Close(descriptor)
	defer unix.PidfdSendSignal(descriptor, unix.SIGKILL, nil, 0)
	if err = owner.Process.Kill(); err != nil {
		testingContext.Fatal(err)
	}
	polls := []unix.PollFd{{Fd: int32(descriptor), Events: unix.POLLIN}}
	deadline := time.Now().Add(5 * time.Second)
	for {
		remaining := time.Until(deadline).Milliseconds()
		if remaining < 1 {
			testingContext.Fatal("core survived helper termination")
		}
		count, err := unix.Poll(polls, int(remaining))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || count != 1 || polls[0].Revents&unix.POLLIN == 0 {
			testingContext.Fatal("core survived helper termination", count, err)
		}
		break
	}
}
