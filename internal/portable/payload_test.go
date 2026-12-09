package portable

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func payloadFixture(testingContext *testing.T) (string, Payload) {
	testingContext.Helper()
	directory := testingContext.TempDir()
	for _, name := range fileNames {
		path := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			testingContext.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("original-"+name), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	data, err := Create(directory, runtime.GOARCH)
	if err != nil {
		testingContext.Fatal(err)
	}
	payload, err := Decode(data, runtime.GOARCH)
	if err != nil {
		testingContext.Fatal(err)
	}
	return directory, payload
}

func TestPayloadPinsEveryPrivilegedResource(testingContext *testing.T) {
	for _, name := range fileNames {
		testingContext.Run(name, func(testingContext *testing.T) {
			directory, payload := payloadFixture(testingContext)
			if err := payload.Verify(directory, false); err != nil {
				testingContext.Fatal(err)
			}
			path := filepath.Join(directory, filepath.FromSlash(name))
			replacement := bytes.Repeat([]byte("x"), int(payload.Files[name].Size))
			if err := os.WriteFile(path, replacement, 0600); err != nil {
				testingContext.Fatal(err)
			}
			if err := payload.Verify(directory, false); err == nil || !strings.Contains(err.Error(), name) {
				testingContext.Fatal("same-size tampered payload was accepted", err)
			}
		})
	}
}

func TestPayloadRejectsMissingResourcesAndInvalidManifests(testingContext *testing.T) {
	directory, payload := payloadFixture(testingContext)
	if err := os.Remove(filepath.Join(directory, "desktun-helper.exe")); err != nil {
		testingContext.Fatal(err)
	}
	if err := payload.Ready(directory); err == nil {
		testingContext.Fatal("missing helper was accepted")
	}
	for _, fixture := range []struct {
		name   string
		change func(*Payload)
	}{
		{name: "wrong version", change: func(value *Payload) { value.Version = "invalid" }},
		{name: "wrong arch", change: func(value *Payload) { value.Arch = "invalid" }},
		{name: "extra path", change: func(value *Payload) { value.Files["../evil.exe"] = File{Size: 1, SHA256: strings.Repeat("a", 64)} }},
		{name: "missing digest", change: func(value *Payload) { value.Files["desktun-helper.exe"] = File{Size: 1} }},
	} {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			_, value := payloadFixture(testingContext)
			fixture.change(&value)
			data, _ := json.Marshal(value)
			if _, err := Decode(data, runtime.GOARCH); err == nil {
				testingContext.Fatal("invalid payload manifest was accepted")
			}
		})
	}
	data, _ := json.Marshal(payload)
	if _, err := Decode(append(data, []byte("{}")...), runtime.GOARCH); err == nil {
		testingContext.Fatal("trailing JSON was accepted")
	}
}

func TestPayloadIdentityIsContentBound(testingContext *testing.T) {
	_, payload := payloadFixture(testingContext)
	original := payload.ID()
	if len(original) != 64 || original != payload.ID() {
		testingContext.Fatal("unstable payload identity")
	}
	file := payload.Files["desktun-helper.exe"]
	file.SHA256 = strings.Repeat("f", 64)
	payload.Files["desktun-helper.exe"] = file
	if original == payload.ID() {
		testingContext.Fatal("changed helper did not change cache identity")
	}
}

func TestBootstrapQuotesDataAndUsesProtectedDestinations(testingContext *testing.T) {
	_, payload := payloadFixture(testingContext)
	script := payload.Script("D:\\DeskTun's $(throw 'bad')\\桌面", []string{"--token", "C:\\用户's path\\令牌.token"})
	for _, expected := range []string{
		"'D:\\DeskTun''s $(throw ''bad'')\\桌面'",
		"'C:\\用户''s path\\令牌.token'",
		"Global\\DeskTunNetworkHelper",
		"GetFolderPath('ProgramFiles')",
		"Verify-Bundle $stage",
		"Verify-Bundle $bundle",
		"$remaining-=$count",
		"[IO.FileShare]::Read",
	} {
		if !strings.Contains(script, expected) {
			testingContext.Fatalf("bootstrap lacks %q", expected)
		}
	}
	if strings.Contains(script, "ExecutionPolicy Bypass") || strings.Contains(script, "Copy-Item") {
		testingContext.Fatal("bootstrap bypasses policy or copies untrusted filesystem metadata")
	}
	encoded := EncodedCommand(script + "\n'😀'")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		testingContext.Fatal(err)
	}
	characters := make([]uint16, len(data)/2)
	for index := range characters {
		characters[index] = uint16(data[index*2]) | uint16(data[index*2+1])<<8
	}
	if string(utf16.Decode(characters)) != script+"\n'😀'" {
		testingContext.Fatal("PowerShell command is not valid UTF-16LE")
	}
	if len(encoded) > 29000 {
		testingContext.Fatal(fmt.Sprintf("bootstrap command exceeds Windows command line budget: %d", len(encoded)))
	}
}
