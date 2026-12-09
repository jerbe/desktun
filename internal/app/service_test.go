package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jerbe/desktun/internal/credentials"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/privilege"
	"strings"
	"sync"
	"testing"
	"time"
)

type cancellingHelper struct {
	started  chan struct{}
	stopped  chan struct{}
	stopOnce sync.Once
}

func TestSnapshotAndDiagnosticsIncludeHelperReadinessError(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	expected := ""
	if err := privilege.Ready(); err != nil {
		expected = err.Error()
	}
	snapshot := service.GetSnapshot()
	if snapshot.HelperError != expected || snapshot.HelperReady != (expected == "") {
		testingContext.Fatalf("helper readiness does not include its actual error: %+v", snapshot)
	}
	var report struct {
		Snapshot model.Snapshot `json:"snapshot"`
		Helper   string         `json:"helperCheck"`
	}
	if err := json.Unmarshal([]byte(service.GetDiagnostics()), &report); err != nil {
		testingContext.Fatal(err)
	}
	if report.Helper != expected || report.Snapshot.HelperError != expected {
		testingContext.Fatalf("diagnostic helper checks disagree: %+v", report)
	}
}

func (helper *cancellingHelper) Ensure(ctx context.Context) error { return nil }
func (helper *cancellingHelper) Call(ctx context.Context, method string, payload, result any) error {
	if method == "start" {
		close(helper.started)
		<-ctx.Done()
		return ctx.Err()
	}
	if method == "stop" {
		helper.stopOnce.Do(func() { close(helper.stopped) })
	}
	return nil
}
func (helper *cancellingHelper) State(ctx context.Context) (privilege.State, error) {
	return privilege.State{Status: model.Status{Phase: "idle"}}, nil
}
func (helper *cancellingHelper) Shutdown() {}

func TestCancellationAfterAcceptedStartAlwaysStopsHelper(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	helper := &cancellingHelper{started: make(chan struct{}), stopped: make(chan struct{})}
	service.helper = helper
	service.coreError = ""
	profile, err := service.SaveProfile(model.Profile{Name: "Cancel test", Host: "127.0.0.1", Port: 1080})
	if err != nil {
		testingContext.Fatal(err)
	}
	if err = service.Connect(profile.ID); err != nil {
		testingContext.Fatal(err)
	}
	select {
	case <-helper.started:
	case <-time.After(3 * time.Second):
		testingContext.Fatal("helper start not reached")
	}
	if err = service.Disconnect(); err != nil {
		testingContext.Fatal(err)
	}
	select {
	case <-helper.stopped:
	case <-time.After(3 * time.Second):
		testingContext.Fatal("cancelled start left a running helper session")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		service.mutex.Lock()
		pending, active := service.pending, service.helperActive
		service.mutex.Unlock()
		if !pending {
			if !active {
				testingContext.Fatal("helper stopped being monitored before recovery completed")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	testingContext.Fatal("connection cancellation did not finish")
}

type memoryKeyring struct {
	values map[string]string
	fail   bool
}

func (backend *memoryKeyring) Set(service, id, password string) error {
	if backend.fail {
		return errors.New("keyring locked")
	}
	backend.values[id] = password
	return nil
}
func (backend *memoryKeyring) Get(service, id string) (string, error) {
	password, exists := backend.values[id]
	if !exists {
		return "", errors.New("not found")
	}
	return password, nil
}
func (backend *memoryKeyring) Delete(service, id string) error {
	if backend.fail {
		return errors.New("keyring locked")
	}
	delete(backend.values, id)
	return nil
}

func TestCredentialFallbackCannotResurrectStalePassword(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	backend := &memoryKeyring{values: map[string]string{}}
	service.vault = credentials.New(backend)
	profile, err := service.SaveProfile(model.Profile{Name: "Authenticated", Host: "127.0.0.1", Port: 1080, Username: "user", Password: "old-secret"})
	if err != nil {
		testingContext.Fatal(err)
	}
	oldKey := profile.CredentialKey()
	backend.fail = true
	profile.Password = "new-secret"
	profile, err = service.SaveProfile(profile)
	if err != nil {
		testingContext.Fatal(err)
	}
	if profile.CredentialKey() == oldKey {
		testingContext.Fatal("password update reused the stale key")
	}
	if password, err := service.vault.Get(profile.CredentialKey()); err != nil || password != "new-secret" {
		testingContext.Fatal("session password unavailable", err)
	}
	if _, err := credentials.New(backend).Get(profile.CredentialKey()); err == nil {
		testingContext.Fatal("restart resurrected stale credentials")
	}
	if strings.Contains(service.ExportConfig(), "credentialId") || strings.Contains(service.ExportConfig(), "secret") {
		testingContext.Fatal("export contains private credential metadata")
	}
}

func TestProfileCRUDAndCredentialFreeExport(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	profile, err := service.SaveProfile(model.Profile{Name: "Local", Host: "127.0.0.1", Port: 1080})
	if err != nil {
		testingContext.Fatal(err)
	}
	if profile.ID == "" || len(service.GetSnapshot().Config.Profiles) != 1 {
		testingContext.Fatal("profile not saved")
	}
	profile.Name = "Renamed"
	if _, err = service.SaveProfile(profile); err != nil {
		testingContext.Fatal(err)
	}
	var exported model.Config
	if err = json.Unmarshal([]byte(service.ExportConfig()), &exported); err != nil || exported.Profiles[0].Name != "Renamed" || exported.Profiles[0].HasPassword {
		testingContext.Fatal("incorrect export", err)
	}
	if err = service.ImportConfig(service.ExportConfig()); err != nil {
		testingContext.Fatal(err)
	}
	if len(service.GetSnapshot().Config.Profiles) != 2 {
		testingContext.Fatal("import should merge profiles")
	}
	if err = service.DeleteProfile(profile.ID); err != nil {
		testingContext.Fatal(err)
	}
	if len(service.GetSnapshot().Config.Profiles) != 1 {
		testingContext.Fatal("delete failed")
	}
}

func TestImportDoesNotAcceptExecutableOptions(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	source := strings.Replace(service.ExportConfig(), `"schemaVersion": 1`, `"schemaVersion": 1, "command": "arbitrary"`, 1)
	if err = service.ImportConfig(source); err == nil {
		testingContext.Fatal("unrecognised option accepted")
	}
}

func TestRepeatedConnectionStateIsRejected(testingContext *testing.T) {
	service, err := New(testingContext.TempDir())
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	service.mutex.Lock()
	service.pending = true
	service.status.Phase = "authorizing"
	service.mutex.Unlock()
	if err = service.Connect("anything"); err == nil {
		testingContext.Fatal("concurrent connection accepted")
	}
	if err = service.SaveSettings(model.Defaults().Settings); err == nil {
		testingContext.Fatal("network settings changed during authorisation")
	}
}
