package portable

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jerbe/desktun/internal/secure"
	"golang.org/x/sys/windows"
)

func TestPowerShell51BootstrapSyntaxAndBoundedCopy(testingContext *testing.T) {
	_, payload := payloadFixture(testingContext)
	script := payload.Script("D:\\解压目录's $(throw 'injection')", []string{"--token", "C:\\路径 with spaces\\token"})
	directory := testingContext.TempDir()
	source := filepath.Join(directory, "source")
	if err := os.WriteFile(source, []byte("hello"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(script))
	check := `
$ErrorActionPreference='Stop'
$script=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('ENCODED'))
$tokens=$null;$failures=$null
$ast=[Management.Automation.Language.Parser]::ParseInput($script,[ref]$tokens,[ref]$failures)
if($failures.Count){throw ($failures | Out-String)}
$copy=$ast.Find({param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Copy-Payload'},$true)
. ([ScriptBlock]::Create($copy.Extent.Text))
$source=Join-Path $env:DESKTUN_COPY_TEST 'source'
$target=Join-Path $env:DESKTUN_COPY_TEST 'target'
Copy-Payload $source $target 5
if([IO.File]::ReadAllText($target) -ne 'hello'){throw 'Copy content mismatch'}
$rejected=$false
try {Copy-Payload $source (Join-Path $env:DESKTUN_COPY_TEST 'short') 4} catch {$rejected=$true}
if(-not $rejected){throw 'Oversized source accepted'}
$rejected=$false
try {Copy-Payload $source (Join-Path $env:DESKTUN_COPY_TEST 'long') 6} catch {$rejected=$true}
if(-not $rejected){throw 'Truncated source accepted'}
`
	check = strings.ReplaceAll(check, "ENCODED", encoded)
	command := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", EncodedCommand(check))
	command.Env = append(os.Environ(), "DESKTUN_COPY_TEST="+directory)
	if output, err := command.CombinedOutput(); err != nil {
		testingContext.Fatalf("PowerShell 5.1 bootstrap check failed: %v\n%s", err, output)
	}
}

func TestIsolatedBootstrapPreparationAndCleanup(testingContext *testing.T) {
	if os.Getenv("DESKTUN_PORTABLE_BOOTSTRAP_TEST") != "1" || !secure.Elevated() {
		testingContext.Skip("isolated ACL integration requires explicit opt-in and an elevated test process")
	}
	name, err := windows.UTF16PtrFromString("Global\\DeskTunNetworkHelper")
	if err != nil {
		testingContext.Fatal(err)
	}
	if handle, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name); err == nil {
		windows.CloseHandle(handle)
		testingContext.Skip("a real DeskTun helper is active")
	} else if err != windows.ERROR_FILE_NOT_FOUND {
		testingContext.Fatal(err)
	}
	directory, _ := payloadFixture(testingContext)
	source := filepath.Join(testingContext.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte("package main\nimport \"fmt\"\nfunc main(){fmt.Print(\"isolated-helper-ran\")}\n"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	helper := filepath.Join(directory, "desktun-helper.exe")
	if err := os.Remove(helper); err != nil {
		testingContext.Fatal(err)
	}
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", helper, source)
	if output, err := build.CombinedOutput(); err != nil {
		testingContext.Fatalf("harmless helper fixture failed: %v\n%s", err, output)
	}
	data, err := Create(directory, runtime.GOARCH)
	if err != nil {
		testingContext.Fatal(err)
	}
	payload, err := Decode(data, runtime.GOARCH)
	if err != nil {
		testingContext.Fatal(err)
	}
	for _, scenario := range []string{"valid", "tampered source", "writable cache"} {
		testingContext.Run(scenario, func(testingContext *testing.T) {
			base := testingContext.TempDir()
			original, err := os.ReadFile(helper)
			if err != nil {
				testingContext.Fatal(err)
			}
			if scenario == "tampered source" {
				modified := append([]byte{}, original...)
				modified[0] ^= 1
				if err := os.WriteFile(helper, modified, 0600); err != nil {
					testingContext.Fatal(err)
				}
				defer os.WriteFile(helper, original, 0600)
			}
			prefix := "$ErrorActionPreference='Stop';$env:PSModulePath=Join-Path $PSHOME 'Modules';$anchor=" + quote(base) + ";" +
				"$acl=Get-Acl -LiteralPath $anchor;$acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;BU)');Set-Acl -LiteralPath $anchor -AclObject $acl;\n"
			if scenario == "writable cache" {
				prefix += "$unsafe=Join-Path $anchor 'DeskTunPortable';New-Item -ItemType Directory -Path $unsafe | Out-Null;" +
					"$acl=Get-Acl -LiteralPath $unsafe;$acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GWGRGX;;;BU)');Set-Acl -LiteralPath $unsafe -AclObject $acl;\n"
			}
			script := payload.Script(directory, nil)
			script = strings.Replace(script, "$base=[Environment]::GetFolderPath('ProgramFiles')", "$base="+quote(base), 1)
			command := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", EncodedCommand(prefix+script))
			output, failure := command.CombinedOutput()
			if scenario == "valid" {
				if failure != nil || !strings.Contains(string(output), "isolated-helper-ran") {
					testingContext.Fatalf("isolated bootstrap failed: %v\n%s", failure, output)
				}
				if _, err := os.Stat(filepath.Join(base, "DeskTunPortable", payload.ID())); !os.IsNotExist(err) {
					testingContext.Fatal("normal exit did not clean the isolated resource bundle", err)
				}
			} else {
				exit, ok := failure.(*exec.ExitError)
				if !ok || exit.ExitCode() != 72 || strings.Contains(string(output), "isolated-helper-ran") {
					testingContext.Fatalf("unsafe bootstrap ran the helper: %v\n%s", failure, output)
				}
			}
		})
	}
}
