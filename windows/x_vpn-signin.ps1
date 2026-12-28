# The existing X_WORK logon entry calls this once. Never kill a port owner.
[CmdletBinding()]
param([switch]$Start, [switch]$Library, [switch]$RestoreTun)
$ErrorActionPreference = 'Stop'

function Get-XVpnPolicy([string[]]$Config) {
    $tun = $false
    $inTun = $false
    $proxy = 0
    $controller = 0
    foreach ($line in $Config) {
        if ($line -match '^\S' -and $line -notmatch '^#') { $inTun = $line -match '^tun:\s*(?:#.*)?$' }
        if ($inTun -and $line -match '^\s+enable:\s*(true|false)\s*(?:#.*)?$') { $tun = $Matches[1] -eq 'true' }
        if ($line -match '^mixed-port:\s*(\d+)') { $proxy = [int]$Matches[1] }
        if ($line -match '^external-controller:\s*[''"]?127\.0\.0\.1:(\d+)') { $controller = [int]$Matches[1] }
    }
    if ($proxy -lt 1 -or $proxy -gt 65535 -or $controller -lt 1 -or $controller -gt 65535 -or $proxy -eq $controller) { throw 'Unsupported controller or mixed port' }
    [pscustomobject]@{ Tun=$tun; Proxy=$proxy; Controller=$controller }
}

function Get-XVpnDecision($Policy, $Status, [hashtable]$Listeners, [int[]]$Cores) {
    $owners = @($Listeners[$Policy.Proxy],$Listeners[$Policy.Controller]) | Where-Object { $_ }
    foreach ($owner in $owners) {
        if ($owner -notin $Cores) { return 'foreign-port' }
    }
    if (@($Cores).Count -gt 1) { return 'multiple-cores' }
    if ($Status.running -and $Status.pid -in $Cores -and $Status.apiOnline -and
        $Listeners[$Policy.Proxy] -eq $Status.pid -and $Listeners[$Policy.Controller] -eq $Status.pid) {
        if ($Policy.Tun -and $Status.tun -and $Status.tunDevice -ne 'vpn_x') { return 'other-tun' }
        if ($Policy.Tun -and !$Status.tun) { return 'tun-offline' }
        return 'online'
    }
    if ($Status.apiOnline -or $Status.running -or @($Cores).Count -or $owners) { return 'busy' }
    return 'stopped'
}

function Get-XVpnHealth($Policy, $Launcher, $Binary) {
    $status = & $Launcher status --json 2>$null | ConvertFrom-Json
    if ($status.app -ne 'x_vpn' -or $status.binary -ne $Binary) { throw 'Core mapping mismatch' }
    $listeners = @{}
    foreach ($row in (& "$env:SystemRoot\System32\netstat.exe" -ano -p tcp)) {
        if ($row -match '^\s*TCP\s+(?:127\.0\.0\.1|0\.0\.0\.0|\[::\]):(\d+)\s+\S+:0\s+\S+\s+(\d+)\s*$') {
            $port = [int]$Matches[1]
            if ($port -in $Policy.Proxy,$Policy.Controller) {
                $owner = [int]$Matches[2]
                if ($listeners[$port] -and $listeners[$port] -ne $owner) { return 'foreign-port' }
                $listeners[$port] = $owner
            }
        }
    }
    if ($LASTEXITCODE) { throw 'Listener inventory unavailable' }
    $cores = @(Get-Process -Name 'mihomo' -ErrorAction SilentlyContinue | ForEach-Object Id)
    Get-XVpnDecision $Policy $status $listeners $cores
}

if ($Library) { return }
$base = Join-Path $env:LOCALAPPDATA 'MihomoClientTrials\Wzk'
$launcher = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps\vpn_x.cmd'
$core = Join-Path $base 'core\mihomo.exe'
$config = Join-Path $base 'core\config.yaml'
$app = Join-Path $base 'app\vpn_x-recovery.exe'
$created = $false
$mutex = [Threading.Mutex]::new($true,'Local\X_WORK.Vpn.SignIn',[ref]$created)
if (!$created) { $mutex.Dispose(); return }
$state = 'unavailable'
try {
    foreach ($f in $launcher,$core,$config,$app) { if (!(Test-Path -LiteralPath $f -PathType Leaf)) { throw 'Missing VPN install' } }
    $policy = Get-XVpnPolicy (Get-Content -LiteralPath $config)
    if ($RestoreTun) { $policy.Tun = $true }
    $state = Get-XVpnHealth $policy $launcher $core
    if ($Start -and $state -eq 'stopped') {
        $request = @{
            FilePath = $app
            ArgumentList = ('--data "{0}\data" --home "{0}\core" --bin "{1}" start' -f $base,$core)
            WorkingDirectory = (Split-Path $app)
            PassThru = $true
            WindowStyle = 'Hidden'
        }
        # Only the VPN launcher can ask for elevation. The dashboard remains a user process.
        if ($policy.Tun) { $request.Verb = 'RunAs' }
        $state = 'start-declined-or-failed'
        $proc = Start-Process @request
        if (!$proc.WaitForExit(25000)) { throw 'Start timeout' }
        $state = 'starting'
    }
    if ($Start -and $state -in 'starting','busy','tun-offline') {
        for ($i=0; $i -lt 6; $i++) {
            Start-Sleep -Milliseconds 900
            $state = Get-XVpnHealth $policy $launcher $core
            if ($state -ne 'busy') { break }
        }
    }
    if ($Start -and $RestoreTun -and $state -eq 'tun-offline') {
        # TUN can be runtime-only even when the subscription YAML omits enable.
        & $launcher tun on *> $null
        $state = Get-XVpnHealth $policy $launcher $core
    }
} catch {
    if ($state -notin 'start-declined-or-failed','unavailable') { $state = 'check-failed' }
} finally {
    $mutex.ReleaseMutex()
    $mutex.Dispose()
}
if ($Start) {
    [IO.File]::WriteAllText((Join-Path $PSScriptRoot 'x_vpn.last'),("$(Get-Date -Format o) $state"))
}
"x_vpn · $state"
if ($state -ne 'online') { exit 1 }
