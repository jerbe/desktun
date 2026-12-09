package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPublishRollsBackIfArchiveIsLocked(testingContext *testing.T) {
	directory, staging := testingContext.TempDir(), testingContext.TempDir()
	target := "windows-amd64"
	plan := distributionPlan{installer: true, portable: true}
	names := windowsArtifacts(target, plan)
	previous := map[string]string{names[0]: "old setup", names[1]: "old zip", checksumFile: strings.Repeat("a", 64) + "  " + names[0] + "\n"}
	for name, content := range previous {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(staging, name), []byte("new "+name), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	path, err := windows.UTF16PtrFromString(filepath.Join(directory, names[1]))
	if err != nil {
		testingContext.Fatal(err)
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if err := publishWindowsArtifacts(directory, staging, target, plan); err == nil {
		testingContext.Fatal("publish unexpectedly replaced a locked archive")
	}
	if _, err := os.Stat(filepath.Join(staging, names[0])); !os.IsNotExist(err) {
		testingContext.Fatalf("expected setup to be moved before rollback: %v", err)
	}
	for name, expected := range previous {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil || string(data) != expected {
			testingContext.Fatalf("could not restore %s: %q %v", name, data, err)
		}
	}
}
