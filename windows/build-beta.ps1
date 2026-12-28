# Build only. Pinned releases and accounts are installed independently.
[CmdletBinding()]
param(
    [string]$GoRoot,
    [string]$Dart,
    [string]$Compiler,
    [string]$Output,
    [switch]$Check
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if (!$Output) { $Output = Join-Path $root ('out\beta-' + [DateTime]::Now.ToString('yyyyMMdd-HHmmss')) }
$outputPath = [IO.Path]::GetFullPath($Output)
if (Test-Path -LiteralPath $outputPath) { throw 'Choose a new build directory.' }
if (!$GoRoot) {
    $pinned = Join-Path $root 'x_chat\out\toolchain\go'
    if (Test-Path -LiteralPath "$pinned\bin\go.exe") { $GoRoot = $pinned }
}
$go = if ($GoRoot) { (Get-Item -LiteralPath "$GoRoot\bin\go.exe").FullName } else { (Get-Command go.exe).Source }
if (!$Compiler) { $Compiler = if ($env:CC) { $env:CC } else { (Get-Command gcc.exe).Source } }
if (!$Dart) { $Dart = (Get-Command dart.exe -ErrorAction Ignore).Source }
$old = @{}
foreach ($k in 'CGO_ENABLED','CC','GOWORK','GOTOOLCHAIN','GOROOT','APPDATA','LOCALAPPDATA','USERPROFILE','HOME','XDG_CACHE_HOME','XDG_CONFIG_HOME','GOCACHE','GOMODCACHE') {
    $old[$k] = [Environment]::GetEnvironmentVariable($k, 'Process')
}
function Invoke-XWorkBuildStep([string]$Tool, [string[]]$Values) {
    & $Tool @Values
    if ($LASTEXITCODE) { throw "Failed step $($Values[0]) in $((Get-Location).Path)" }
}
Push-Location -LiteralPath $root
try {
    if ($GoRoot) { $env:GOROOT = $GoRoot }
    $env:GOWORK = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:CGO_ENABLED = '0'
    $env:GOCACHE = & $go env GOCACHE
    $env:GOMODCACHE = & $go env GOMODCACHE
    [void][IO.Directory]::CreateDirectory($outputPath)
    if ($Check) {
        Invoke-XWorkBuildStep $go @('test','-mod=readonly','./cmd/...','./desk','./todo','./drafts')
        Invoke-XWorkBuildStep $go @('vet','-mod=readonly','./cmd/...','./desk','./todo','./drafts')
        Invoke-XWorkBuildStep 'node.exe' (@('--test') + (Get-ChildItem .\cloud -Filter '*.test.mjs' -File).FullName)
    }
    foreach ($pair in @(@('x_todo','./cmd/x_todo'),@('x_task','./cmd/x_task'),@('x_cal','./cmd/x_cloud'))) {
        Invoke-XWorkBuildStep $go @('build','-mod=readonly','-trimpath','-buildvcs=false','-ldflags','-s -w','-o',"$outputPath\$($pair[0]).exe",$pair[1])
    }
    Copy-Item -LiteralPath "$outputPath\x_cal.exe" -Destination "$outputPath\x_drive.exe"
    [void][IO.Directory]::CreateDirectory("$outputPath\cloud")
    $runtime = @(Get-ChildItem -LiteralPath .\cloud -File -Filter '*.mjs' | Where-Object { $_.Name -notlike '*.test.mjs' })
    foreach ($file in $runtime) {
        Copy-Item -LiteralPath $file.FullName -Destination (Join-Path "$outputPath\cloud" $file.Name)
    }
    if (!(Test-Path -LiteralPath "$outputPath\cloud\index.mjs" -PathType Leaf)) { throw 'Missing local cloud runtime.' }
    if ($Check) {
        Invoke-XWorkBuildStep "$outputPath\x_task.exe" @('--demo','--once','ports','7897')
        Invoke-XWorkBuildStep "$outputPath\x_cal.exe" @('--demo','today')
        Invoke-XWorkBuildStep "$outputPath\x_drive.exe" @('--demo','-w','1','ls')
    }
    if ($Check) {
        & .\x_chat\build.ps1 -Target test -HubRoot $root -GoRoot $GoRoot
        & .\x_chat\build.ps1 -Target vet -HubRoot $root -GoRoot $GoRoot
    }
    & .\x_chat\build.ps1 -Target app -HubRoot $root -GoRoot $GoRoot
    Copy-Item -LiteralPath .\x_chat\out\x_chat.exe -Destination $outputPath
    if ($Dart) {
        Set-Location -LiteralPath "$root\x_vpn"
        if ($Check) {
            Invoke-XWorkBuildStep $Dart @('test','test/todo_panel_test.dart','test/screen_test.dart','test/width_test.dart')
        }
        Invoke-XWorkBuildStep $Dart @('compile','exe','bin/mihomo_tui.dart','-o',"$outputPath\x_vpn_beta.exe")
    } else { Write-Warning 'Dart SDK unavailable. The existing VPN launcher remains usable.' }
    foreach ($name in 'x_slack','x_notion','x_git','x_mail') {
        Set-Location -LiteralPath "$root\$name"
        $mod = "$outputPath\$name.beta.mod"
        Copy-Item -LiteralPath .\go.mod -Destination $mod
        Copy-Item -LiteralPath .\go.sum -Destination "$outputPath\$name.beta.sum"
        if ($name -ne 'x_slack') { Invoke-XWorkBuildStep $go @('mod','edit',"-replace=github.com/Bowen-Xue-ac2/x_work=$root",$mod) }
        $tests = @('./...')
        $packages = $tests
        $flags = '-s -w'
        if ($name -eq 'x_mail') {
            $env:CGO_ENABLED = '1'
            $env:CC = $Compiler
            $flags += ' -X main.version=X_WORK-β-local'
            # Keep configuration and cache tests away from the user profile.
            foreach ($k in 'APPDATA','LOCALAPPDATA','USERPROFILE','HOME','XDG_CACHE_HOME','XDG_CONFIG_HOME') {
                $dir = "$outputPath\test-home\$k"
                [void][IO.Directory]::CreateDirectory($dir)
                [Environment]::SetEnvironmentVariable($k, $dir, 'Process')
            }
            $packages = @('./cli','./app','./fetcher','./internal/editor','.')
            $tests = @('-run','Test(VimSavesComposer|MailTodo|MailboxFlagsAndCache|ShellInput|Search|BuildSearch|FetchEnvelope)') + $packages
        }
        if ($Check) {
            Invoke-XWorkBuildStep $go (@('test','-mod=readonly','-modfile',$mod) + $tests)
            Invoke-XWorkBuildStep $go (@('vet','-mod=readonly','-modfile',$mod) + $packages)
        }
        Invoke-XWorkBuildStep $go @('build','-mod=readonly','-modfile',$mod,'-trimpath','-buildvcs=false','-ldflags',$flags,'-o',"$outputPath\$name.exe",'.')
    }
    "Built X_WORK β in $outputPath"
} finally {
    Pop-Location
    foreach ($k in $old.Keys) { [Environment]::SetEnvironmentVariable($k, $old[$k], 'Process') }
}
