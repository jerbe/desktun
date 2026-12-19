package config

import (
	"encoding/json"
	"github.com/jerbe/desktun/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtomicConfigAndSecretRemoval(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "config.json")
	store, err := Open(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	value := store.Get()
	value.Profiles = append(value.Profiles, model.Profile{ID: model.NewID(), Name: "demo", Host: "127.0.0.1", Port: 1080, Username: "user", Password: "do-not-persist", HasPassword: true})
	if err = store.Save(value); err != nil {
		testingContext.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "do-not-persist") {
		testingContext.Fatal("plaintext password persisted")
	}
	value.Settings.MTU = 1420
	if err = store.Save(value); err != nil {
		testingContext.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil || reopened.Get().Settings.MTU != 1420 {
		testingContext.Fatal("configuration not replaced atomically", err)
	}
}

func TestInvalidFilePreserved(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "config.json")
	original := []byte(`{"schemaVersion":99}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		testingContext.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		testingContext.Fatal("unknown schema accepted")
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(original) {
		testingContext.Fatal("invalid file overwritten")
	}
}

func TestSnapshotsDoNotShareSlices(testingContext *testing.T) {
	store, _ := Open(filepath.Join(testingContext.TempDir(), "config.json"))
	value := store.Get()
	value.Settings.BypassCIDRs = append(value.Settings.BypassCIDRs, "192.0.2.0/24")
	if len(store.Get().Settings.BypassCIDRs) != 0 {
		testingContext.Fatal("mutable snapshot escaped")
	}
}

func TestIPv6SettingCompatibilityAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data, err := json.Marshal(model.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(data), `"proxyIPv6":false,`, "", 1)
	if strings.Contains(legacy, "proxyIPv6") {
		t.Fatal("legacy fixture still contains new field")
	}
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if store.Get().Settings.ProxyIPv6 {
		t.Fatal("legacy configs must default to IPv4 only")
	}
	for _, enabled := range []bool{true, false} {
		value := store.Get()
		value.Settings.ProxyIPv6 = enabled
		if err := store.Save(value); err != nil {
			t.Fatal(err)
		}
		reopened, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if reopened.Get().Settings.ProxyIPv6 != enabled {
			t.Fatal("IPv6 setting was not persisted")
		}
	}
}
