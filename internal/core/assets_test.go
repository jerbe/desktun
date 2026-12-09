package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResourceHashAndArchitectureVerification(testingContext *testing.T) {
	directory := testingContext.TempDir()
	path := filepath.Join(directory, BinaryName())
	if err := os.WriteFile(path, []byte("original-core"), 0700); err != nil {
		testingContext.Fatal(err)
	}
	digest, _ := Digest(path)
	manifest := Manifest{Version: Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Files: map[string]string{BinaryName(): digest}}
	if runtime.GOOS == "windows" {
		driver := filepath.Join(directory, "wintun.dll")
		_ = os.WriteFile(driver, []byte("driver"), 0600)
		manifest.Files["wintun.dll"], _ = Digest(driver)
	}
	encoded, _ := json.Marshal(manifest)
	_ = os.WriteFile(filepath.Join(directory, "manifest.json"), encoded, 0600)
	if err := Verify(directory, false); err != nil {
		testingContext.Fatal(err)
	}
	if err := VerifyTarget(directory, "wrong-os", runtime.GOARCH); err == nil {
		testingContext.Fatal("cross-target validation accepted wrong OS")
	}
	_ = os.WriteFile(path, []byte("replaced-core"), 0700)
	if err := Verify(directory, false); err == nil {
		testingContext.Fatal("modified core accepted")
	}
}
