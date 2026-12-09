#ifndef AppVersion
  #define AppVersion "0.1.0"
#endif
#ifndef TargetArch
  #define TargetArch "amd64"
#endif

[Setup]
AppId={{D3B8346F-C5AD-4F28-9F2C-E8E7B28EFA59}
AppName=DeskTun
AppVersion={#AppVersion}
AppPublisher=DeskTun
DefaultDirName={autopf}\DeskTun
DisableDirPage=yes
DefaultGroupName=DeskTun
PrivilegesRequired=admin
#if TargetArch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif
OutputDir={#OutputDir}
OutputBaseFilename=DeskTun-{#AppVersion}-windows-{#TargetArch}-setup
SetupIconFile={#SourceDir}\DeskTun.ico
UninstallDisplayIcon={app}\desktun.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
CloseApplicationsFilter=desktun.exe
RestartApplications=no
MinVersion=10.0.22000

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs; Excludes: "install.ps1"

[Icons]
Name: "{group}\DeskTun"; Filename: "{app}\desktun.exe"
Name: "{autodesktop}\DeskTun"; Filename: "{app}\desktun.exe"; Tasks: desktopicon

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; Flags: unchecked

[Run]
Filename: "{app}\desktun.exe"; Description: "Launch DeskTun"; Flags: nowait postinstall skipifsilent runasoriginaluser

[Code]
function ValidateInstallationPath(): Boolean;
var
  Script, Parameters, InstallPath: String;
  ExitCode: Integer;
begin
  InstallPath := ExpandConstant('{app}');
  StringChangeEx(InstallPath, '''', '''''', True);
  Script := '$ErrorActionPreference=''Stop'';$root=''' + InstallPath + ''';' +
    '$base=[Environment]::GetFolderPath(''ProgramFiles'');' +
    'if([IO.Path]::GetFullPath($root) -ne (Join-Path $base ''DeskTun'')){exit 1};' +
    '$items=@();for($p=$root;;$p=[IO.Path]::GetDirectoryName($p)){' +
    'if(Test-Path -LiteralPath $p){$items+=Get-Item -LiteralPath $p -Force};' +
    'if($p -eq $base){break};if(-not $p -or $p -eq [IO.Path]::GetPathRoot($p)){exit 1}};' +
    'if(Test-Path -LiteralPath $root){$items+=Get-ChildItem -LiteralPath $root -Recurse -Force};' +
    '$trusted=@(''S-1-5-18'',''S-1-5-32-544'',''S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464'');' +
    'foreach($item in $items){if($item.Attributes -band [IO.FileAttributes]::ReparsePoint){exit 1};' +
    '$acl=Get-Acl -LiteralPath $item.FullName;if($acl.GetOwner([Security.Principal.SecurityIdentifier]).Value -notin $trusted){exit 1};' +
    'foreach($rule in $acl.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier])){' +
    'if($rule.AccessControlType -ne ''Allow'' -or ($rule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)){continue};' +
    'if(($rule.FileSystemRights.value__ -band 0x500D0156) -and $rule.IdentityReference.Value -notin $trusted){exit 1}}};exit 0';
  Parameters := '-NoLogo -NoProfile -NonInteractive -Command "& { ' + Script + ' }"';
  Result := Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'), Parameters, '', SW_HIDE, ewWaitUntilTerminated, ExitCode) and (ExitCode = 0);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ExitCode: Integer;
begin
  Result := '';
  if not ValidateInstallationPath() then
  begin
    Result := 'The installation path contains unsafe permissions, links or junctions. Installation has been stopped.';
    Exit;
  end;
  if CheckForMutexes('Global\DeskTunNetworkHelper') then
    Result := 'Please quit DeskTun from its tray menu before installing or upgrading.';
  if (Result = '') and FileExists(ExpandConstant('{app}\desktun-helper.exe')) then
  begin
    if not Exec(ExpandConstant('{app}\desktun-helper.exe'), '--recover', '', SW_HIDE, ewWaitUntilTerminated, ExitCode) or (ExitCode <> 0) then
      Result := 'Network recovery did not complete. Run DeskTun recovery before upgrading.';
  end;
end;

function InitializeUninstall(): Boolean;
var
  ExitCode: Integer;
begin
  Result := False;
  if not ValidateInstallationPath() then
  begin
    MsgBox('The installation path is unsafe. Uninstall has been stopped to protect other files.', mbError, MB_OK);
    Exit;
  end;
  if CheckForMutexes('Global\DeskTunNetworkHelper') then
  begin
    MsgBox('Please quit DeskTun from its tray menu before uninstalling.', mbError, MB_OK);
    Exit;
  end;
  if FileExists(ExpandConstant('{app}\desktun-helper.exe')) then
  begin
    if not Exec(ExpandConstant('{app}\desktun-helper.exe'), '--recover', '', SW_HIDE, ewWaitUntilTerminated, ExitCode) or (ExitCode <> 0) then
    begin
      MsgBox('Network recovery did not complete. Uninstall has been stopped.', mbError, MB_OK);
      Exit;
    end;
  end;
  Result := True;
end;
