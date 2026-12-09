package secure

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestTokenFileOwnerAndACL(testingContext *testing.T) {
	owner, err := Owner()
	if err != nil {
		testingContext.Fatal(err)
	}
	token, err := NewToken()
	if err != nil {
		testingContext.Fatal(err)
	}
	path, err := TokenFile(testingContext.TempDir(), token)
	if err != nil {
		testingContext.Fatal(err)
	}
	defer os.Remove(path)
	actual, err := ReadToken(path, owner)
	if err != nil || actual != token {
		testingContext.Fatal("secure token could not be read", err)
	}
}

func TestCheckInstallRejectsUninstalledPathsWithInstructions(testingContext *testing.T) {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		testingContext.Fatal(err)
	}
	extracted := filepath.Join(testingContext.TempDir(), "desktun-helper.exe")
	if err := os.WriteFile(extracted, []byte("test helper"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	otherVolume := `D:\`
	if strings.EqualFold(filepath.VolumeName(programFiles), "D:") {
		otherVolume = `C:\`
	}
	for name, path := range map[string]string{
		"extracted archive": extracted,
		"matching prefix":   filepath.Join(programFiles+"-copy", "DeskTun", "desktun-helper.exe"),
		"parent traversal":  filepath.Join(programFiles, "..", "DeskTun", "desktun-helper.exe"),
		"other drive":       filepath.Join(otherVolume, "Program Files", "DeskTop", "desktun-helper.exe"),
	} {
		testingContext.Run(name, func(testingContext *testing.T) {
			err := CheckInstall(path)
			if err == nil {
				testingContext.Fatal("uninstalled helper was accepted")
			}
			for _, expected := range []string{path, filepath.Join(programFiles, "DeskTun"), "Setup", "ZIP 免安装版", "开始菜单"} {
				if !strings.Contains(err.Error(), expected) {
					testingContext.Fatalf("missing installation instruction %q: %v", expected, err)
				}
			}
		})
	}
}

func TestInstallACLRejectsOrdinaryUserWrite(testingContext *testing.T) {
	for _, fixture := range []struct {
		name       string
		descriptor string
		extra      string
		allowed    bool
	}{
		{name: "administrator write and user read", descriptor: "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGX;;;BU)", allowed: true},
		{name: "authenticated user write", descriptor: "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;GW;;;AU)"},
		{name: "user write", descriptor: "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;BU)"},
		{name: "trusted installer may maintain installation", descriptor: "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + trustedInstallerSID + ")", extra: trustedInstallerSID, allowed: true},
		{name: "trusted installer is not a token owner", descriptor: "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + trustedInstallerSID + ")"},
	} {
		testingContext.Run(fixture.name, func(testingContext *testing.T) {
			descriptor, err := windows.SecurityDescriptorFromString(fixture.descriptor)
			if err != nil {
				testingContext.Fatal(err)
			}
			if err := checkACL(descriptor, fixture.extra); (err == nil) != fixture.allowed {
				testingContext.Fatalf("unexpected installation ACL result: %v", err)
			}
		})
	}
}

func TestNativeProgramFilesInstallProtection(testingContext *testing.T) {
	if os.Getenv("DESKTUN_NATIVE_READ_TEST") != "1" {
		testingContext.Skip("native read-only checks are disabled")
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		testingContext.Fatal(err)
	}
	if err := CheckInstall(programFiles); err != nil {
		testingContext.Fatal("system Program Files was rejected", err)
	}
}

func setTestDirectorySecurity(testingContext *testing.T, path, sddl string) {
	testingContext.Helper()
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		testingContext.Fatal(err)
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		testingContext.Fatal(err)
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		testingContext.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, acl, nil); err != nil {
		testingContext.Fatal(err)
	}
}

func TestStateDirectoryIsProtectedAtCreationAndRepairsOnlyEmptyLegacyDirectories(testingContext *testing.T) {
	if !Elevated() {
		testingContext.Skip("isolated administrator-owned ACL checks require an elevated test process")
	}
	for _, scenario := range []string{"new directory", "empty legacy directory", "nonempty legacy directory", "safe existing directory"} {
		testingContext.Run(scenario, func(testingContext *testing.T) {
			parent := testingContext.TempDir()
			unsafeSecurity := "O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGWGX;;;BU)"
			setTestDirectorySecurity(testingContext, parent, unsafeSecurity)
			path := filepath.Join(parent, "DeskTun")
			journal := filepath.Join(path, "journal.json")
			if scenario != "new directory" {
				if err := os.Mkdir(path, 0700); err != nil {
					testingContext.Fatal(err)
				}
				setTestDirectorySecurity(testingContext, path, unsafeSecurity)
			}
			if scenario == "safe existing directory" {
				setTestDirectorySecurity(testingContext, path, "O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
			}
			if scenario == "nonempty legacy directory" || scenario == "safe existing directory" {
				if err := os.WriteFile(journal, []byte("preserve recovery records"), 0600); err != nil {
					testingContext.Fatal(err)
				}
			}
			err := ensureStateDirectory(path)
			if scenario == "nonempty legacy directory" {
				if err == nil {
					testingContext.Fatal("unsafe recovery records were accepted")
				}
			} else {
				if err != nil {
					testingContext.Fatal(err)
				}
				descriptor, err := stateDirectorySecurity(path)
				if err != nil {
					testingContext.Fatal(err)
				}
				if err := checkACL(descriptor, ""); err != nil {
					testingContext.Fatal("state directory inherited ordinary-user write access", err)
				}
				control, _, err := descriptor.Control()
				if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
					testingContext.Fatal("state directory DACL is not protected", err)
				}
			}
			if scenario == "nonempty legacy directory" || scenario == "safe existing directory" {
				data, err := os.ReadFile(journal)
				if err != nil || string(data) != "preserve recovery records" {
					testingContext.Fatal("existing recovery records changed", err)
				}
			}
		})
	}
}

func TestStateDirectoryRejectsReparsePointsAndFiles(testingContext *testing.T) {
	if !Elevated() {
		testingContext.Skip("isolated administrator-owned ACL checks require an elevated test process")
	}
	parent := testingContext.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		testingContext.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(target, link); err != nil {
		testingContext.Fatal(err)
	}
	file := filepath.Join(parent, "file")
	if err := os.WriteFile(file, []byte("preserve"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	for _, path := range []string{link, file} {
		if err := ensureStateDirectory(path); err == nil {
			testingContext.Fatalf("unsafe state path was accepted: %s", path)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "preserve" {
		testingContext.Fatal("existing file changed", err)
	}
}
