package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerbe/desktun/internal/logbook"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/network"
	"github.com/jerbe/desktun/internal/recovery"
)

type memoryNetwork struct{ values map[string]string }

func (driver *memoryNetwork) Current(ctx context.Context, mutation network.Mutation) (string, error) {
	if value := driver.values[mutation.Prefix]; value != "" {
		return value, nil
	}
	return "absent", nil
}
func (driver *memoryNetwork) Set(ctx context.Context, mutation network.Mutation, desired string) error {
	driver.values[mutation.Prefix] = desired
	return nil
}

func testManager(testingContext *testing.T) *Manager {
	testingContext.Helper()
	manager, err := New(testingContext.TempDir(), testingContext.TempDir(), logbook.New())
	if err != nil {
		testingContext.Fatal(err)
	}
	manager.driver = &memoryNetwork{values: map[string]string{}}
	return manager
}

func waitManager(testingContext *testing.T, manager *Manager) {
	testingContext.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := manager.Wait(ctx); err != nil {
		testingContext.Fatal(err)
	}
}

func TestStartupFailureReturnsToRecoverableState(testingContext *testing.T) {
	manager := testManager(testingContext)
	request := model.StartRequest{Profile: model.Profile{Name: "Test", Host: "127.0.0.1", Port: 1080}, Settings: model.Defaults().Settings}
	if err := manager.Start(request); err != nil {
		testingContext.Fatal(err)
	}
	waitManager(testingContext, manager)
	status := manager.Status()
	if status.Phase != "failed" || status.Error == "" || len(manager.journal.Entries) != 0 {
		testingContext.Fatalf("unexpected failure state: %+v", status)
	}
	if err := manager.Recover(context.Background()); err != nil {
		testingContext.Fatal(err)
	}
	if manager.Status().Phase != "idle" {
		testingContext.Fatal("recovery did not return to idle")
	}
}

func TestCancellationAndDuplicateStartAreSerialized(testingContext *testing.T) {
	manager := testManager(testingContext)
	request := model.StartRequest{Profile: model.Profile{Name: "Test", Host: "127.0.0.1", Port: 1080}, Settings: model.Defaults().Settings}
	manager.operation.Lock()
	if err := manager.Start(request); err != nil {
		manager.operation.Unlock()
		testingContext.Fatal(err)
	}
	duplicateError := manager.Start(request)
	recoveryError := manager.Recover(context.Background())
	manager.Stop()
	stopping := manager.Status().Phase
	manager.operation.Unlock()
	waitManager(testingContext, manager)
	if duplicateError == nil || recoveryError == nil {
		testingContext.Fatal("conflicting operation accepted")
	}
	if stopping != "stopping" {
		testingContext.Fatalf("stop request left the session in %q", stopping)
	}
	if manager.Status().Phase != "idle" {
		testingContext.Fatal("cancellation did not complete rollback")
	}
}

func TestRestartRecoversJournalButPreservesExternalChanges(testingContext *testing.T) {
	directory := testingContext.TempDir()
	journal, err := recovery.Open(filepath.Join(directory, "journal.json"))
	if err != nil {
		testingContext.Fatal(err)
	}
	driver := &memoryNetwork{values: map[string]string{}}
	mutation := network.Mutation{Kind: "dns", Prefix: "test-dns", After: "ours"}
	if err = journal.Apply(context.Background(), driver, mutation); err != nil {
		testingContext.Fatal(err)
	}
	manager, err := New(directory, testingContext.TempDir(), logbook.New())
	if err != nil {
		testingContext.Fatal(err)
	}
	manager.driver = driver
	if manager.Status().Phase != "recoveryRequired" {
		testingContext.Fatal("unfinished journal ignored")
	}
	driver.values[mutation.Prefix] = "external"
	if err = manager.Recover(context.Background()); err == nil || manager.Status().Phase != "recoveryRequired" || driver.values[mutation.Prefix] != "external" {
		testingContext.Fatal("external network change overwritten", err)
	}
	driver.values[mutation.Prefix] = "ours"
	if err = manager.Recover(context.Background()); err != nil {
		testingContext.Fatal(err)
	}
	if manager.Status().Phase != "idle" || driver.values[mutation.Prefix] != "absent" {
		testingContext.Fatal("journal recovery incomplete")
	}
}

func TestOutboundMonitorDetectsInterfaceReplacement(testingContext *testing.T) {
	selected := model.Network{Name: "secondary", Index: 5, Gateway4: "192.0.2.1", Addresses: []string{"192.0.2.2/24"}}
	if !sameOutbound(selected, selected) {
		testingContext.Fatal("same selected interface was rejected")
	}
	replacement := selected
	replacement.Index++
	if sameOutbound(selected, replacement) {
		testingContext.Fatal("replacement interface with the same name was accepted")
	}
}
