param([switch]$Uninstall)
$ErrorActionPreference = 'Stop'
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw '请在管理员 PowerShell 中运行此安装脚本。'
}
$targetDirectory = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'DeskTun'
$resolvedTarget = [IO.Path]::GetFullPath($targetDirectory)
$expectedTarget = [IO.Path]::GetFullPath((Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'DeskTun'))
if ($resolvedTarget -ne $expectedTarget) { throw '安装目标路径不符合预期。' }
function Assert-ProtectedPath([string]$Path) {
    $items = @()
    $programFiles = [Environment]::GetFolderPath('ProgramFiles')
    for ($current = $Path; ; $current = [IO.Path]::GetDirectoryName($current)) {
        if (Test-Path -LiteralPath $current) { $items += Get-Item -LiteralPath $current -Force }
        if ($current -eq $programFiles) { break }
        if (-not $current -or $current -eq [IO.Path]::GetPathRoot($current)) { throw '安装路径不在 Program Files 中。' }
    }
    if (Test-Path -LiteralPath $Path) { $items += Get-ChildItem -LiteralPath $Path -Recurse -Force }
    $trusted = @('S-1-5-18', 'S-1-5-32-544', 'S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464')
    foreach ($item in $items) {
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '安装目录不能包含重解析点、联接或符号链接。' }
        $security = Get-Acl -LiteralPath $item.FullName
        if ($security.GetOwner([Security.Principal.SecurityIdentifier]).Value -notin $trusted) { throw '安装目录或文件不属于受信任的管理员。' }
        foreach ($rule in $security.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])) {
            if ($rule.AccessControlType -ne 'Allow' -or ($rule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)) { continue }
            if (($rule.FileSystemRights.value__ -band 0x500D0156) -and $rule.IdentityReference.Value -notin $trusted) { throw '现有安装路径可被普通用户修改，已停止安装或卸载。' }
        }
    }
}
Assert-ProtectedPath $resolvedTarget
if (Get-Process -Name desktun,desktun-helper -ErrorAction SilentlyContinue) { throw '请先从托盘退出 DeskTun。' }
$installedHelper = Join-Path $resolvedTarget 'desktun-helper.exe'
if (Test-Path -LiteralPath $installedHelper) {
    & $installedHelper --recover
    if ($LASTEXITCODE -ne 0) { throw '网络恢复失败，已停止安装或卸载。' }
}
$shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'DeskTun.lnk'
if ($Uninstall) {
    if (Test-Path -LiteralPath $shortcut) { Remove-Item -LiteralPath $shortcut }
    if (Test-Path -LiteralPath $resolvedTarget) { Remove-Item -LiteralPath $resolvedTarget -Recurse }
    Write-Output '已卸载应用。用户配置与系统凭据保留。'
    exit
}
if (-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot 'core\manifest.json'))) { throw '请完整解压发布包后安装。' }
if (Get-ChildItem -LiteralPath $PSScriptRoot -Recurse -Force | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint }) { throw '安装来源不能包含重解析点。' }
New-Item -ItemType Directory -Path $resolvedTarget -Force | Out-Null
Get-ChildItem -LiteralPath $PSScriptRoot | Where-Object Name -ne 'install.ps1' | Copy-Item -Destination $resolvedTarget -Recurse -Force
$administratorSid = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$acl = Get-Acl -LiteralPath $resolvedTarget
$acl.SetOwner($administratorSid)
Set-Acl -LiteralPath $resolvedTarget -AclObject $acl
Assert-ProtectedPath $resolvedTarget
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($shortcut)
$link.TargetPath = Join-Path $resolvedTarget 'desktun.exe'
$link.IconLocation = (Join-Path $resolvedTarget 'desktun.exe') + ',0'
$link.Save()
Write-Output "已安装至 $resolvedTarget。请从开始菜单以普通用户身份启动 DeskTun。"
