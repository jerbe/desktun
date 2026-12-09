package app

import (
	"path/filepath"
	"testing"

	"github.com/jerbe/desktun/internal/distribution"
	"github.com/jerbe/desktun/internal/secure"
)

func TestPortableConfigurationLivesBesideExecutable(testingContext *testing.T) {
	previous := distribution.Mode
	distribution.Mode = "portable"
	defer func() { distribution.Mode = previous }()
	base, err := secure.InstallDirectory()
	if err != nil {
		testingContext.Fatal(err)
	}
	service, err := New("")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer service.Close()
	snapshot := service.GetSnapshot()
	if snapshot.Distribution != "portable" || snapshot.DataDirectory != filepath.Join(base, "data") {
		testingContext.Fatalf("portable configuration escaped its program directory: %+v", snapshot)
	}
	override := testingContext.TempDir()
	overridden, err := New(override)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer overridden.Close()
	if overridden.GetSnapshot().DataDirectory != override {
		testingContext.Fatal("explicit configuration directory was ignored")
	}
}
