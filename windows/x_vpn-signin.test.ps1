$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\x_vpn-signin.ps1" -Library
$policy = Get-XVpnPolicy @('mixed-port: 7897',"external-controller: '127.0.0.1:9097'",'tun:','    enable: true','dns:','    enable: false')
if (!$policy.Tun -or $policy.Controller -ne 9097 -or $policy.Proxy -ne 7897) { throw 'policy' }
function Test-XVpnDecision($Expected,$Status,$Listeners,[int[]]$CoreIds) {
    $actual=Get-XVpnDecision $policy $Status $Listeners $CoreIds
    if ($actual -ne $Expected) { throw "Expected $Expected, got $actual" }
}
$healthy=@{running=$true;pid=100;apiOnline=$true;tun=$true;tunDevice='vpn_x'}
$off=@{running=$false;pid=0;apiOnline=$false;tun=$false}
Test-XVpnDecision 'online' $healthy @{7897=100;9097=100} @(100)
Test-XVpnDecision 'stopped' $off @{} @()
Test-XVpnDecision 'busy' $off @{} @(100)
Test-XVpnDecision 'busy' $healthy @{9097=100} @(100)
Test-XVpnDecision 'multiple-cores' $healthy @{7897=100;9097=100} @(100,200)
Test-XVpnDecision 'foreign-port' $off @{7897=200} @()
Test-XVpnDecision 'foreign-port' $healthy @{7897=200;9097=100} @(100)
$healthy.tunDevice='other'
Test-XVpnDecision 'other-tun' $healthy @{7897=100;9097=100} @(100)
$healthy.tun=$false
Test-XVpnDecision 'tun-offline' $healthy @{7897=100;9097=100} @(100)
$policy.Tun=$false
Test-XVpnDecision 'online' $healthy @{7897=100;9097=100} @(100)
'PASS · config + 10 startup cases'
