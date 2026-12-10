param([Parameter(Mandatory)] [ValidateSet('amd64', 'arm64')] [string] $Architecture)

$ErrorActionPreference = 'Stop'
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class ReleaseIconCheck {
    [DllImport("shell32.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true)]
    public static extern uint ExtractIconExW(string path, int index, out IntPtr large, out IntPtr small, uint count);
    [DllImport("user32.dll")]
    public static extern bool DestroyIcon(IntPtr icon);
}
'@

function Assert-EmbeddedIcon([string] $Exe, [int] $Index = 0) {
    $large = [IntPtr]::Zero
    $small = [IntPtr]::Zero
    try {
        $count = [ReleaseIconCheck]::ExtractIconExW($Exe, $Index, [ref] $large, [ref] $small, 1)
        if ($count -eq 0 -or $count -eq [uint32]::MaxValue -or $large -eq [IntPtr]::Zero -or $small -eq [IntPtr]::Zero) {
            $code = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
            throw "Windows could not extract both icon sizes for resource $Index from $Exe (count=$count, large=$large, small=$small, error=$code)"
        }
        if ($Index -eq 0) { Write-Host "Extracted the application icon at both sizes (count=$count)" }
    } finally {
        if ($large -ne [IntPtr]::Zero) { [void] [ReleaseIconCheck]::DestroyIcon($large) }
        if ($small -ne [IntPtr]::Zero) { [void] [ReleaseIconCheck]::DestroyIcon($small) }
    }
}

$expectedIcons = @{
    '.conf' = -100; '.cfg' = -100; '.txt' = -101; '.md' = -102; '.markdown' = -102
    '.yaml' = -103; '.yml' = -103; '.json' = -104; '.xml' = -105; '.toml' = -106
    '.csv' = -107; '.tsv' = -108; '.ini' = -109; '.log' = -110; '.sql' = -112
    '.html' = -113; '.css' = -114; '.js' = -116; '.ts' = -117; '.py' = -121; '.java' = -126
}
$id = 'dev.vivapad.app'
$stem = "build/release/packages/vivapad-$($env:RELEASE_TAG.Substring(1))-windows-$Architecture"
$scratch = Join-Path $env:RUNNER_TEMP "vivapad-release-icons-$Architecture"
$installDir = Join-Path $scratch 'installed'
try {
    Expand-Archive -LiteralPath "$stem.zip" -DestinationPath $scratch
    $zipExe = Join-Path $scratch 'vivapad.exe'
    Assert-EmbeddedIcon $zipExe
    foreach ($index in ($expectedIcons.Values | Sort-Object -Unique)) {
        Assert-EmbeddedIcon $zipExe $index
    }
    Write-Host "Windows extracted the app and document icons from the $Architecture ZIP"

    if ($Architecture -eq 'amd64') {
        $setup = Start-Process -FilePath "${stem}-setup.exe" -ArgumentList '/S', "/D=$installDir" -Wait -PassThru
        if ($setup.ExitCode -ne 0) { throw "VivaPad setup exited with $($setup.ExitCode)" }

        $installedExe = Join-Path $installDir 'vivapad.exe'
        Assert-EmbeddedIcon $installedExe
        $icon = '"{0}",0' -f $installedExe
        $capabilities = (Get-ItemProperty 'HKCU:\Software\RegisteredApplications').$id
        $capabilitiesKey = "HKCU:\$capabilities"
        $appIcon = Get-ItemPropertyValue -LiteralPath $capabilitiesKey -Name 'ApplicationIcon'
        if ($appIcon -ne $icon) { throw "Default Apps points to '$appIcon', expected '$icon'" }
        $openWithIcon = (Get-Item -LiteralPath 'HKCU:\Software\Classes\Applications\vivapad.exe\DefaultIcon').GetValue('')
        if ($openWithIcon -ne $icon) { throw "Open with points to '$openWithIcon', expected '$icon'" }

        $associations = Get-Item -LiteralPath "$capabilitiesKey\FileAssociations"
        $extensions = $associations.GetValueNames()
        foreach ($ext in $expectedIcons.Keys) {
            if ($ext -notin $extensions) { throw "Missing VivaPad file association for $ext" }
        }
        $iconPattern = '^' + [regex]::Escape(('"{0}",' -f $installedExe)) + '(?<index>-\d+)$'
        foreach ($ext in $extensions) {
            $progID = $associations.GetValue($ext)
            $fileIcon = (Get-Item -LiteralPath "HKCU:\Software\Classes\$progID\DefaultIcon").GetValue('')
            if ($fileIcon -notmatch $iconPattern) { throw "$ext has invalid icon location '$fileIcon'" }
            $index = [int] $Matches['index']
            if ($expectedIcons.ContainsKey($ext) -and $index -ne $expectedIcons[$ext]) {
                throw "$ext uses icon $index, expected $($expectedIcons[$ext])"
            }
            Assert-EmbeddedIcon $installedExe $index
        }
        Write-Host "Default Apps and all $($extensions.Count) file associations point to valid embedded icons"
    }
} finally {
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    if (Test-Path -LiteralPath $uninstaller) {
        Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait
    }
    if (Test-Path -LiteralPath $scratch) { Remove-Item -LiteralPath $scratch -Recurse -Force }
}
