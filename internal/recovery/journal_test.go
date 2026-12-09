package recovery

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jerbe/desktun/internal/network"
)

type fakeDriver struct {
	values         map[string]string
	fail           bool
	undone         []string
	ignoreDNSWrite bool
	reusedRoute    bool
}

func (driver *fakeDriver) Current(_ context.Context, mutation network.Mutation) (string, error) {
	if mutation.Kind == "route" && driver.reusedRoute {
		if mutation.AllowExisting {
			return "present", nil
		}
		return "absent", nil
	}
	value := driver.values[mutation.Prefix]
	if value == "" {
		value = "absent"
	}
	return value, nil
}
func (driver *fakeDriver) Set(_ context.Context, mutation network.Mutation, value string) error {
	if mutation.Kind == "dns" && driver.ignoreDNSWrite {
		return nil
	}
	driver.values[mutation.Prefix] = value
	if value == "absent" {
		driver.undone = append(driver.undone, mutation.Prefix)
	}
	if driver.fail && value == "present" {
		return errors.New("injected interruption after write")
	}
	return nil
}

func TestDNSApplyAndRestoreRequireReadback(testingContext *testing.T) {
	ctx := context.Background()
	path := filepath.Join(testingContext.TempDir(), "journal.json")
	journal, err := Open(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	const before = "192.0.2.1|0"
	const after = "127.0.0.1|0"
	driver := &fakeDriver{values: map[string]string{"dns": before}, ignoreDNSWrite: true}
	mutation := network.Mutation{Kind: "dns", Interface: "ethernet", DNSFamily: 4, Prefix: "dns", After: after}
	if err := journal.Apply(ctx, driver, mutation); err == nil || len(journal.Entries) != 1 || journal.Entries[0].State != "prepared" {
		testingContext.Fatalf("unchanged DNS accepted: %v, entries=%+v", err, journal.Entries)
	}
	if err := journal.Restore(ctx, driver); err != nil || len(journal.Entries) != 0 {
		testingContext.Fatalf("could not clear unapplied DNS transaction: %v", err)
	}
	driver.ignoreDNSWrite = false
	if err := journal.Apply(ctx, driver, mutation); err != nil {
		testingContext.Fatal(err)
	}
	driver.ignoreDNSWrite = true
	if err := journal.Restore(ctx, driver); err == nil || len(journal.Entries) != 1 || journal.Entries[0].State != "applied" || driver.values["dns"] != after {
		testingContext.Fatalf("unrestored DNS lost its journal: %v, entries=%+v", err, journal.Entries)
	}
	reopened, err := Open(path)
	if err != nil || !reopened.HasDNSChanges() {
		testingContext.Fatalf("recoverable DNS transaction was lost: %v", err)
	}
	driver.ignoreDNSWrite = false
	if err := reopened.Restore(ctx, driver); err != nil || reopened.HasDNSChanges() || driver.values["dns"] != before {
		testingContext.Fatalf("retry failed to restore DNS: %v", err)
	}
}

func TestRecoverDoesNotReuseForeignRoute(testingContext *testing.T) {
	journal, err := Open(filepath.Join(testingContext.TempDir(), "journal.json"))
	if err != nil {
		testingContext.Fatal(err)
	}
	mutation := network.Mutation{Kind: "route", Interface: "ethernet", Prefix: "192.0.2.1/32", After: "present", AllowExisting: true}
	driver := &fakeDriver{values: map[string]string{}}
	if err := journal.Apply(context.Background(), driver, mutation); err != nil {
		testingContext.Fatal(err)
	}
	driver.reusedRoute = true
	if err := journal.Restore(context.Background(), driver); err != nil || len(driver.undone) != 0 || len(journal.Entries) != 0 {
		testingContext.Fatalf("foreign route was treated as owned: %v, removed=%v", err, driver.undone)
	}
}

func TestPreparedMutationRecoveredAfterRestart(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "journal.json")
	journal, _ := Open(path)
	driver := &fakeDriver{values: map[string]string{}, fail: true}
	mutation := network.Mutation{Kind: "route", Prefix: "192.0.2.1/32", After: "present"}
	if err := journal.Apply(context.Background(), driver, mutation); err == nil {
		testingContext.Fatal("injection ignored")
	}
	journal, err := Open(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	if err = journal.Restore(context.Background(), driver); err != nil {
		testingContext.Fatal(err)
	}
	if driver.values[mutation.Prefix] != "absent" || len(journal.Entries) != 0 {
		testingContext.Fatal("incomplete rollback")
	}
}

func TestReverseRestoreAndIdempotence(testingContext *testing.T) {
	journal, _ := Open(filepath.Join(testingContext.TempDir(), "journal.json"))
	driver := &fakeDriver{values: map[string]string{}}
	for _, prefix := range []string{"first", "second"} {
		if err := journal.Apply(context.Background(), driver, network.Mutation{Kind: "route", Prefix: prefix, After: "present"}); err != nil {
			testingContext.Fatal(err)
		}
	}
	if err := journal.Restore(context.Background(), driver); err != nil {
		testingContext.Fatal(err)
	}
	if len(driver.undone) != 2 || driver.undone[0] != "second" || driver.undone[1] != "first" {
		testingContext.Fatal(driver.undone)
	}
	if err := journal.Restore(context.Background(), driver); err != nil {
		testingContext.Fatal(err)
	}
	if len(driver.undone) != 2 {
		testingContext.Fatal("restore not idempotent")
	}
}

func TestExternalChangesArePreserved(testingContext *testing.T) {
	journal, _ := Open(filepath.Join(testingContext.TempDir(), "journal.json"))
	driver := &fakeDriver{values: map[string]string{}}
	mutation := network.Mutation{Kind: "dns", Prefix: "dns", After: "present"}
	if err := journal.Apply(context.Background(), driver, mutation); err != nil {
		testingContext.Fatal(err)
	}
	driver.values["dns"] = "another-program"
	if err := journal.Restore(context.Background(), driver); err == nil {
		testingContext.Fatal("expected recovery conflict")
	}
	if driver.values["dns"] != "another-program" || len(journal.Entries) != 1 {
		testingContext.Fatal("external settings overwritten")
	}
}

func TestPreexistingResourceNotOwned(testingContext *testing.T) {
	journal, _ := Open(filepath.Join(testingContext.TempDir(), "journal.json"))
	driver := &fakeDriver{values: map[string]string{"existing": "present"}}
	if err := journal.Apply(context.Background(), driver, network.Mutation{Kind: "route", Prefix: "existing", After: "present"}); err != nil {
		testingContext.Fatal(err)
	}
	if len(journal.Entries) != 0 {
		testingContext.Fatal("preexisting resource recorded as owned")
	}
}

func TestAutomaticWindowsDNSRestoreRecognizesLegacyJournal(testingContext *testing.T) {
	for _, scenario := range []struct {
		name, before, current, want string
		conflict                    bool
	}{
		{name: "already restored", before: "192.0.2.1|1", current: "|1", want: "|1"},
		{name: "still owned", before: "192.0.2.1|1", current: "127.0.0.1|0", want: "192.0.2.1|1"},
		{name: "external static DNS", before: "192.0.2.1|1", current: "192.0.2.2|0", want: "192.0.2.2|0", conflict: true},
		{name: "external automatic DNS", before: "192.0.2.1|0", current: "|1", want: "|1", conflict: true},
	} {
		testingContext.Run(scenario.name, func(testingContext *testing.T) {
			path := filepath.Join(testingContext.TempDir(), "journal.json")
			journal, err := Open(path)
			if err != nil {
				testingContext.Fatal(err)
			}
			mutation := network.Mutation{Kind: "dns", DNSFamily: 4, Prefix: "dns", Before: scenario.before, After: "127.0.0.1|0"}
			journal.Entries = []Entry{{Mutation: mutation, State: "applied"}}
			if err := journal.persist(); err != nil {
				testingContext.Fatal(err)
			}
			reopened, err := Open(path)
			if err != nil {
				testingContext.Fatal(err)
			}
			driver := &fakeDriver{values: map[string]string{"dns": scenario.current}}
			err = reopened.Restore(context.Background(), driver)
			if (err != nil) != scenario.conflict || driver.values["dns"] != scenario.want || (len(reopened.Entries) > 0) != scenario.conflict {
				testingContext.Fatalf("DNS=%q, entries=%v, error=%v", driver.values["dns"], reopened.Entries, err)
			}
		})
	}
}
