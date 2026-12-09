package portable

import (
	"path/filepath"

	"github.com/jerbe/desktun/internal/secure"
	"golang.org/x/sys/windows"
)

func Directory() (string, error) {
	payload, err := Embedded()
	if err != nil {
		return "", err
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(programFiles, "DeskTunPortable", payload.ID()), nil
}

func Command(source string, arguments []string) (string, string, error) {
	payload, err := Embedded()
	if err != nil {
		return "", "", err
	}
	if err := payload.Verify(source, false); err != nil {
		return "", "", err
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", "", err
	}
	if err := secure.CheckInstall(programFiles); err != nil {
		return "", "", err
	}
	system, err := windows.KnownFolderPath(windows.FOLDERID_System, 0)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo -NoProfile -NonInteractive -EncodedCommand " + EncodedCommand(payload.Script(source, arguments)), nil
}
