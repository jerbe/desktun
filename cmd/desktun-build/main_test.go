package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReleaseBuildArguments(testingContext *testing.T) {
	for _, targetOS := range []string{"windows", "linux", "darwin"} {
		testingContext.Run(targetOS+"/desktop", func(testingContext *testing.T) {
			linker := "-s -w"
			if targetOS == "windows" {
				linker += " -H=windowsgui"
			}
			wanted := []string{"build", "-trimpath", "-tags", "production,purego,gtk3", "-ldflags", linker}
			if arguments := releaseBuildArgs(targetOS, true); !slices.Equal(arguments, wanted) {
				testingContext.Fatalf("got %q, want %q", arguments, wanted)
			}
		})
		testingContext.Run(targetOS+"/helper", func(testingContext *testing.T) {
			wanted := []string{"build", "-trimpath", "-ldflags", "-s -w"}
			if arguments := releaseBuildArgs(targetOS, false); !slices.Equal(arguments, wanted) {
				testingContext.Fatalf("got %q, want %q", arguments, wanted)
			}
		})
	}
}

func TestCrossPlatformArchivesPreserveExecutableModes(testingContext *testing.T) {
	directory := testingContext.TempDir()
	files := []string{"DeskTun.app/Contents/MacOS/desktun", "helpers/desktun-helper", "core/tun2socks", "install.sh", "docs/user-guide.md"}
	for _, name := range files {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			testingContext.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("test"), 0644); err != nil {
			testingContext.Fatal(err)
		}
	}
	output := filepath.Join(testingContext.TempDir(), "desktun.zip")
	if err := archive(directory, output); err != nil {
		testingContext.Fatal(err)
	}
	reader, err := zip.OpenReader(output)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != len(files) {
		testingContext.Fatal("archive is incomplete")
	}
	for _, entry := range reader.File {
		wanted := os.FileMode(0755)
		if strings.HasPrefix(entry.Name, "docs/") {
			wanted = 0644
		}
		if entry.Mode().Perm() != wanted {
			testingContext.Fatalf("%s: got %o, want %o", entry.Name, entry.Mode().Perm(), wanted)
		}
	}
}
