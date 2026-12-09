package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreRuntimeDependencyNotices(testingContext *testing.T) {
	moduleDirectory := testingContext.TempDir()
	if err := os.WriteFile(filepath.Join(moduleDirectory, "LICENSE"), []byte("dependency-license"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	item := map[string]any{"Module": map[string]string{"Path": "example.com/dependency", "Version": "v1.2.3", "Dir": moduleDirectory}}
	encoded, _ := json.Marshal(item)
	data := append(append([]byte("{}\n"), encoded...), encoded...)
	output := testingContext.TempDir()
	if err := collectNotices(data, output); err != nil {
		testingContext.Fatal(err)
	}
	license, err := os.ReadFile(filepath.Join(output, "example.com_dependency-LICENSE.txt"))
	if err != nil || string(license) != "dependency-license" {
		testingContext.Fatal("license missing", err)
	}
	summary, err := os.ReadFile(filepath.Join(output, "DEPENDENCIES.txt"))
	if err != nil || strings.Count(string(summary), "example.com/dependency v1.2.3") != 1 {
		testingContext.Fatal("dependency not deduplicated", err)
	}
}
