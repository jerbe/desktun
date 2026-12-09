package portable

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf16"
)

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func EncodedCommand(script string) string {
	characters := utf16.Encode([]rune(script))
	data := make([]byte, len(characters)*2)
	for index, character := range characters {
		data[index*2] = byte(character)
		data[index*2+1] = byte(character >> 8)
	}
	return base64.StdEncoding.EncodeToString(data)
}

func (payload Payload) Script(source string, arguments []string) string {
	var script strings.Builder
	script.WriteString("$ErrorActionPreference='Stop';$env:PSModulePath=Join-Path $PSHOME 'Modules';\n")
	fmt.Fprintf(&script, "$source=%s;$bundleID=%s;\n$files=@(\n", quote(source), quote(payload.ID()))
	for _, name := range fileNames {
		file := payload.Files[name]
		fmt.Fprintf(&script, "@{Name=%s;Hash=%s;Size=%d}\n", quote(strings.ReplaceAll(name, "/", "\\")), quote(file.SHA256), file.Size)
	}
	script.WriteString(")\n$helperArgs=@(")
	for index, argument := range arguments {
		if index > 0 {
			script.WriteString(",")
		}
		script.WriteString(quote(argument))
	}
	script.WriteString(")\n")
	script.WriteString(bootstrapScript)
	return script.String()
}

const bootstrapScript = `
$base=[Environment]::GetFolderPath('ProgramFiles')
$cache=Join-Path $base 'DeskTunPortable'
$bundle=Join-Path $cache $bundleID
$trusted=@('S-1-5-18','S-1-5-32-544','S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464')
function Assert-ProtectedPath([string]$path) {
    for($current=$path;;$current=[IO.Path]::GetDirectoryName($current)) {
        if(Test-Path -LiteralPath $current) {
            $item=Get-Item -LiteralPath $current -Force
            if($item.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Reparse point in protected cache'}
            $acl=Get-Acl -LiteralPath $current
            if($acl.GetOwner([Security.Principal.SecurityIdentifier]).Value -notin $trusted){throw 'Untrusted cache owner'}
            foreach($rule in $acl.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier])) {
                if($rule.AccessControlType -ne 'Allow' -or ($rule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)){continue}
                if(($rule.FileSystemRights.value__ -band 0x500D0156) -and $rule.IdentityReference.Value -notin $trusted){throw 'Writable protected cache'}
            }
        }
        if($current -eq $base){return}
        if(-not $current -or $current -eq [IO.Path]::GetPathRoot($current)){throw 'Invalid cache path'}
    }
}
function Protect([string]$path) {
    $acl=Get-Acl -LiteralPath $path
    $acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;BU)')
    Set-Acl -LiteralPath $path -AclObject $acl
}
function Verify-Bundle([string]$path) {
    foreach($file in $files) {
        $target=Join-Path $path $file.Name
        Assert-ProtectedPath $target
        $item=Get-Item -LiteralPath $target -Force
        if($item.PSIsContainer -or $item.Length -ne $file.Size){throw 'Invalid payload size'}
        if((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $file.Hash){throw 'Payload hash mismatch'}
    }
}
function Copy-Payload([string]$sourcePath,[string]$target,[long]$size) {
    $inputFile=$null
    $outputFile=$null
    try {
        $inputFile=[IO.File]::Open($sourcePath,[IO.FileMode]::Open,[IO.FileAccess]::Read,[IO.FileShare]::Read)
        $outputFile=[IO.File]::Open($target,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None)
        $buffer=New-Object byte[] 65536
        $remaining=$size
        while($remaining -gt 0) {
            $count=$inputFile.Read($buffer,0,[int][Math]::Min($remaining,$buffer.Length))
            if($count -eq 0){throw 'Incomplete source payload'}
            $outputFile.Write($buffer,0,$count)
            $remaining-=$count
        }
        if($inputFile.ReadByte() -ne -1){throw 'Source payload exceeds expected size'}
    } finally {
        if($inputFile){$inputFile.Dispose()}
        if($outputFile){$outputFile.Dispose()}
    }
}
function Test-ActiveHelper {
    try {
        $mutex=[Threading.Mutex]::OpenExisting('Global\DeskTunNetworkHelper')
        $mutex.Dispose()
        return $true
    } catch [Threading.WaitHandleCannotBeOpenedException] { return $false }
}
$lock=$null
$stage=$null
$prepared=$false
$exitCode=72
try {
    Assert-ProtectedPath $cache
    if((Test-Path -LiteralPath $cache) -and -not (Test-Path -LiteralPath $cache -PathType Container)){throw 'Invalid cache directory'}
    New-Item -ItemType Directory -Path $cache -Force | Out-Null
    Protect $cache
    Assert-ProtectedPath $cache
    $deadline=[DateTime]::UtcNow.AddSeconds(20)
    do {
        try {$lock=[IO.File]::Open((Join-Path $cache '.prepare.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)}
        catch [IO.IOException] {if([DateTime]::UtcNow -ge $deadline){throw};Start-Sleep -Milliseconds 200}
    } until($lock)
    if(Test-ActiveHelper){throw 'Another DeskTun helper is active'}
    if(-not (Test-Path -LiteralPath $bundle)) {
        $stage=Join-Path $cache ('.stage-'+[Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $stage | Out-Null
        Protect $stage
        foreach($file in $files) {
            $target=Join-Path $stage $file.Name
            $parent=Split-Path -LiteralPath $target
            if(-not (Test-Path -LiteralPath $parent)){New-Item -ItemType Directory -Path $parent | Out-Null;Protect $parent}
            Copy-Payload (Join-Path $source $file.Name) $target $file.Size
            Protect $target
        }
        Verify-Bundle $stage
        Move-Item -LiteralPath $stage -Destination $bundle
        $stage=$null
    }
    Verify-Bundle $bundle
    $prepared=$true
    $helper=Join-Path $bundle 'desktun-helper.exe'
    & $helper @helperArgs
    $exitCode=$LASTEXITCODE
} catch {Write-Error -ErrorRecord $_ -ErrorAction Continue}
finally {
    if($stage -and (Test-Path -LiteralPath $stage)) {
        try {Assert-ProtectedPath $stage;Remove-Item -LiteralPath $stage -Recurse -Force} catch {}
    }
    if($prepared -and -not (Test-ActiveHelper)) {
        try {Verify-Bundle $bundle;Remove-Item -LiteralPath $bundle -Recurse -Force} catch {}
    }
    if($lock){$lock.Dispose()}
}
exit $exitCode
`
