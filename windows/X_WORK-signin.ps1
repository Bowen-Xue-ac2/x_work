# User logon only. The interactive terminal and the independent services have different lifetimes.
$ErrorActionPreference = 'Stop'
$bin = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps'
$hub = Join-Path $bin 'x_work.ps1'
$terminal = Join-Path $bin 'wt.exe'
$pwsh = Join-Path $PSHOME 'pwsh.exe'
$scriptFile = Get-Item -LiteralPath $hub
if ($scriptFile.LinkType) { $scriptFile = $scriptFile.ResolveLinkTarget($true) }
$homeDir = $scriptFile.DirectoryName
$vpn = Join-Path $PSScriptRoot 'x_vpn-signin.ps1'
if (Test-Path -LiteralPath $vpn -PathType Leaf) {
    try {
        $vpnArgs = '-NoProfile -NoLogo -NonInteractive -File "' + $vpn + '" -Start -RestoreTun'
        Start-Process -FilePath $pwsh -ArgumentList $vpnArgs -WindowStyle Hidden -WorkingDirectory $homeDir
    } catch { Write-Warning 'x_vpn startup unavailable. Check x_vpn status.' }
}
$failed = $false
try {
    $argsText = '-w new new-tab --title X_WORK --startingDirectory "' + $homeDir + '" "' + $pwsh + '" -NoLogo -NoProfile -File "' + $hub + '"'
    Start-Process -FilePath $terminal -ArgumentList $argsText -WorkingDirectory $homeDir -WindowStyle Normal
} catch {
    try {
        Start-Process -FilePath $pwsh -ArgumentList ('-NoLogo -NoProfile -File "' + $hub + '"') -WorkingDirectory $homeDir -WindowStyle Normal
    } catch { $failed = $true }
}
if ($failed) { exit 1 }
