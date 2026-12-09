package core

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSupervisorChild(testingContext *testing.T) {
	if os.Getenv("DESKTUN_SUPERVISOR_TEST") != "child" {
		return
	}
	_, _ = os.Stdout.WriteString("ready\n")
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestSupervisorStopsChildWhenParentPipeCloses(testingContext *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSupervisorChild$")
	command.Env = append(os.Environ(), "DESKTUN_SUPERVISOR_TEST=child")
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	outputReader, outputWriter := io.Pipe()
	defer outputReader.Close()
	defer outputWriter.Close()
	command.Stdout = outputWriter
	done := make(chan error, 1)
	go func() { done <- superviseCommand(command, reader) }()
	ready := make(chan bool, 1)
	go func() { ready <- bufio.NewScanner(outputReader).Scan() }()
	select {
	case <-ready:
	case <-ctx.Done():
		testingContext.Fatal("supervised child did not start")
	}
	writer.Close()
	select {
	case err := <-done:
		if err == nil || command.ProcessState == nil || command.ProcessState.Success() {
			testingContext.Fatal("child was not terminated", err)
		}
	case <-ctx.Done():
		testingContext.Fatal("supervised child survived parent pipe closure")
	}
}

func TestRecoveryRemovesOnlyCoreConfigurations(testingContext *testing.T) {
	directory := testingContext.TempDir()
	for _, name := range []string{"core-stale.json", "journal.json", "network.lock"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("{}"), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	if err := CleanupState(directory); err != nil {
		testingContext.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(directory, "core-stale.json")); !os.IsNotExist(err) {
		testingContext.Fatal("stale core credential file was not removed")
	}
	if _, err := os.Stat(filepath.Join(directory, "journal.json")); err != nil {
		testingContext.Fatal("recovery journal was removed", err)
	}
}
