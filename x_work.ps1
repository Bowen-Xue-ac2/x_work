# PowerShell launcher. Use the installed wrappers so each client keeps its own startup settings.
$bin = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps'
$apps = @(
    @{Name='x_mail';   File='x_mail.ps1';   Keys='1','mail','mail_x'; Label='Inbox';       Color='78;201;176'}
    @{Name='x_chat';   File='x_chat.ps1';   Keys='2','chat','wechat','weixin','wx','slack','x_slack','tg','tele','telegram','wa','whatsapp'; Label='Slack / WeChat / Telegram / WhatsApp'; Color='72;211;143'}
    @{Name='x_notion'; File='x_notion.ps1'; Keys='3','notion';        Label='Notes';       Color='156;220;254'}
    @{Name='x_vpn';    File='vpn_x.cmd';    Keys='4','vpn','vpn_x';   Label='VPN control'; Color='255;213;128'}
    @{Name='x_git';    File='x_git.ps1';    Keys='5','git','github';  Label='GitHub';      Color='244;135;113'}
    @{Name='x_cal';    File='x_cal.ps1';    Keys='6','cal','calendar','gcal'; Label='Google Calendar'; Color='145;170;255'}
    @{Name='x_drive';  File='x_drive.ps1';  Keys='7','drive','cloud'; Label='Google / OneDrive / Quark'; Color='241;174;249'}
    @{Name='x_task';   File='x_task.ps1';   Keys='8','task','tasks','htop','taskmgr'; Label='Task manager'; Color='78;201;176'}
    @{Name='x_todo';   File='x_todo.ps1';   Keys='t','todo','todoist'; Label='Todoist'; Color='198;160;255'}
)

function Start-XWorkNetworkPanel($launcher) {
    # Use the same mapped directories and core. A standalone vpn_x command
    # keeps the installed UI, including its normal start and recovery paths.
    $exe = Join-Path $env:LOCALAPPDATA 'Programs\X_work\x_vpn_beta.exe'
    $scriptFile = Get-Item -LiteralPath $PSCommandPath
    if ($scriptFile.LinkType) { $scriptFile = $scriptFile.ResolveLinkTarget($true) }
    $mapping = Join-Path $scriptFile.DirectoryName 'x_vpn\.local'
    $data = Get-Item -LiteralPath (Join-Path $mapping 'data') -ErrorAction SilentlyContinue
    $core = Get-Item -LiteralPath (Join-Path $mapping 'core') -ErrorAction SilentlyContinue
    if (!(Test-Path -LiteralPath $exe -PathType Leaf) -or !$core.LinkType -or !$data.LinkType) {
        & $launcher
        return
    }
    $dataDir = $data.ResolveLinkTarget($true).FullName
    $homeDir = $core.ResolveLinkTarget($true).FullName
    $binary = Join-Path $homeDir 'mihomo.exe'
    if (!(Test-Path -LiteralPath $binary -PathType Leaf)) { & $launcher; return }
    $savedPanel,$savedScan,$savedColor = $env:X_WORK_TODO_PANEL,$env:MIHOMO_TUI_NO_SCAN,$env:NO_COLOR
    try {
        $env:X_WORK_TODO_PANEL = '1'
        $env:MIHOMO_TUI_NO_SCAN = '1'
        if ($plain) { $env:NO_COLOR = '1' }
        & $launcher status --json *> $null
        if ($LASTEXITCODE) {
            & $launcher start
            if ($LASTEXITCODE) { return }
        }
        & $exe --data $dataDir --home $homeDir --bin $binary
        $goHome = $LASTEXITCODE -eq 75 -and $env:X_WORK_PICKER -ne '1'
    } finally {
        $env:X_WORK_TODO_PANEL,$env:MIHOMO_TUI_NO_SCAN,$env:NO_COLOR = $savedPanel,$savedScan,$savedColor
    }
    if ($goHome) {
        if ($plain) { & $PSCommandPath --no-color } else { & $PSCommandPath }
        $global:LASTEXITCODE = 0
    }
}

function Start-XWorkClient($app, $clientArgs) {
    $path = Join-Path $bin $app.File
    if ($app.ContainsKey('LegacyFile') -and -not (Test-Path -LiteralPath $path -PathType Leaf)) {
        $path = Join-Path $bin $app.LegacyFile
    }
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Missing launcher: $path"
    }
    if ($app.Name -eq 'x_vpn' -and !$clientArgs.Count) { Start-XWorkNetworkPanel $path; return }
    if (-not $plain) { & $path @clientArgs; return }
    if ($app.Name -in 'x_git','x_notion' -and '--no-color' -notin $clientArgs) { $clientArgs = @('--no-color') + $clientArgs }
    $saved = $env:NO_COLOR
    try {
        $env:NO_COLOR = '1'
        & $path @clientArgs
    } finally { $env:NO_COLOR = $saved }
}

function Start-XWorkPickerClient($app, $clientArgs) {
    $previous = $env:X_WORK_PICKER
    try {
        $env:X_WORK_PICKER = '1'
        Start-XWorkClient $app $clientArgs
    } finally { $env:X_WORK_PICKER = $previous }
}

$plain = ![string]::IsNullOrEmpty($env:NO_COLOR)
if ($args.Count -gt 0 -and $args[0] -eq '--no-color') { $plain = $true; $args = @($args | Select-Object -Skip 1) }
$demo = $args.Count -eq 1 -and $args[0] -eq '--demo'
if ($demo) { $args = @() }
if ($args.Count -eq 1 -and $args[0] -eq '--version') { 'X_WORK β'; return }
if ($args.Count -gt 0) {
    $choice = $args[0]
    if ($choice -eq 'agent') {
        $scriptFile = Get-Item -LiteralPath $PSCommandPath
        if ($scriptFile.LinkType) { $scriptFile = $scriptFile.ResolveLinkTarget($true) }
        Get-Content -LiteralPath (Join-Path $scriptFile.DirectoryName 'agent.md') -Encoding utf8
        return
    }
    if ($choice -in 'files','attachments' -or ($choice -in '--help','-h','help' -and $args[1] -in 'files','attachments')) {
        function Write-FileHeading([string]$Title) {
            if ($plain -or [Console]::IsOutputRedirected) { "  ◆  $Title" }
            else { "  $([char]27)[1;38;5;81m◆  $Title$([char]27)[0m" }
        }
        Write-FileHeading 'Chat  ·  x_work chat'
        '  1–5 → open N → Ctrl+O or files → download 12 all'
        '  files 12                         List files on message 12'
        '  download 12 1,3-5 --out "D:\My files"'
        '  upload "D:\My files\report.pdf"  Preview target and files'
        '  upload --apply                   Send the preview once · Esc cancels'
        Write-FileHeading 'Mail  ·  x_work mail shell'
        '  fetch INBOX                      Use the UID shown by fetch'
        '  files INBOX 42                   List parts of UID 42'
        '  download INBOX 42 all --out "D:\My files"'
        '  upload report.pdf notes.txt --to reader@example.org --subject "Review"'
        '  upload --apply                   Send the last preview · cancel discards'
        '  For a one-shot send, add --apply to the full upload command.'
        '  PowerShell / CMD direct access     x_work mail files INBOX 42 --json'
        Write-FileHeading 'Local storage'
        '  Default Downloads · existing files kept · quote paths with spaces'
        '  x_work agent     Platform limits, safeguards and verification'
        return
    }
    if ($choice -eq 'drafts') {
        & (Join-Path $env:LOCALAPPDATA 'Programs\X_work\x_todo.exe') @args
        exit $LASTEXITCODE
    }
    if ($choice -eq 'pair') {
        Start-XWorkClient $apps[1] @($args)
        exit $LASTEXITCODE
    }
    if ($choice -in '--help','-h','help') {
        'x_work [--no-color] [--demo | --list | CLIENT [ARGS...]]'
        'X_WORK β    mail · chat · notion · vpn · git · cal · drive · task · todo'
        'Home   1–8 launch   T Todoist   N notifications   [ ] filter   / search   R sync   Q exit'
        'Task   x_work task   ·   x_work task ports 7897   ·   x_work task --help'
        'Notice   Enter preview   O open   Ctrl+T add to Todoist   L chat logins'
        'Chat   1 / 2 Slack   3 WeChat   4 Telegram   5 WhatsApp   x_work tg   x_work wa'
        'Files  x_work files   ·   x_work mail shell   ·   x_work chat → Ctrl+O'
        'Guide  x_work agent   ·   x_work CLIENT --help'
        'Login  x_chat pair   x_work pair 3    WeChat background  x_chat session status'
        'Back   cd or cd ..    Home   cd home'
        'Drafts  x_work drafts   ·   drafts show ID   ·   drafts export ID FILE'
        return
    }
    if ($choice -ne '--list') {
        foreach ($app in $apps) {
            if ($choice -eq $app.Name -or $choice -in $app.Keys) {
                $clientArgs = @($args | Select-Object -Skip 1)
                if ($choice -in 'slack','x_slack') { $clientArgs = @('slack') + $clientArgs }
                if ($choice -in 'tg','tele','telegram') { $clientArgs = @('-w','4') + $clientArgs }
                if ($choice -in 'wa','whatsapp') { $clientArgs = @('-w','5') + $clientArgs }
                if ($choice -in 'wechat','weixin','wx') {
                    if ($clientArgs.Count -gt 0 -and $clientArgs[0] -in 'login','sync','check','status','send','db','local') {
                        $clientArgs = @('wechat') + $clientArgs
                    } else { $clientArgs = @('-w','3') + $clientArgs }
                }
                Start-XWorkClient $app $clientArgs
                exit $LASTEXITCODE
            }
        }
        Write-Error 'Unknown client. Run x_work --list.'
        exit 2
    }
}

$interactive = -not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected -and '--list' -notin $args
$picker = Join-Path $env:LOCALAPPDATA 'Programs\X_work\x_todo.exe'
if ($interactive -and (Test-Path -LiteralPath $picker -PathType Leaf)) {
    $opts = @('picker')
    if ($demo) { $opts += '--demo' }
    if ($plain) { $opts += '--no-color' }
    while ($true) {
        & $picker @opts
        $choice = $LASTEXITCODE
        if ($choice -eq 0) { return }
        if ($choice -lt 11 -or $choice -gt (10 + $apps.Count)) { break }
        $launchArgs = @()
        if ($demo) { $launchArgs += '--demo' }
        try { Start-XWorkPickerClient $apps[$choice - 11] @($launchArgs) }
        catch { Write-Warning $_.Exception.Message }
    }
}
if ($demo -and $interactive) { throw 'Home demo requires x_todo.exe.' }
$vt = $interactive -and $Host.UI.SupportsVirtualTerminal -and !$env:NO_COLOR
$esc = [char]27
function Format-XWorkText($rgb, $label) {
    if ($vt -and -not $plain) { return "${esc}[1;38;2;${rgb}m${label}${esc}[0m" }
    return $label
}

$index = 0
$redraw = $false
while ($true) {
    $lines = @(
        ''
        '  ' + (Format-XWorkText '78;201;176' 'X_WORK β') + '   /   Choose a client'
        ''
        for ($i = 0; $i -lt $apps.Count; $i++) {
            $app = $apps[$i]
            $mark = if ($interactive -and $i -eq $index) { '>' } else { ' ' }
            $name = Format-XWorkText $app.Color ('{0}  {1,-10}' -f $app.Keys[0], $app.Name)
            "  $mark  $name  $($app.Label)"
        }
        ''
        if ($interactive) { "  Up/Down  Enter  |  1-8  |  T Todoist  |  Q quit" }
    )
    if (-not $interactive) { $lines; return }
    if ($redraw -and [Console]::WindowWidth -gt 36 -and [Console]::CursorTop -ge $lines.Count) {
        [Console]::SetCursorPosition(0, [Console]::CursorTop - $lines.Count)
    }
    [Console]::WriteLine(($lines -join [Environment]::NewLine))
    $redraw = $true
    $key = [Console]::ReadKey($true)
    if ($key.Key -in 'Escape','Q') { return }
    if ($key.Key -in 'UpArrow','K') { $index = ($index + $apps.Count - 1) % $apps.Count; continue }
    if ($key.Key -in 'DownArrow','J') { $index = ($index + 1) % $apps.Count; continue }
    if ($key.Key -eq 'T') { $index = $apps.Count - 1 }
    elseif ($key.KeyChar -match '^[1-8]$') { $index = [int][string]$key.KeyChar - 1 }
    elseif ($key.Key -ne 'Enter') { continue }
    $redraw = $false
    try { Start-XWorkPickerClient $apps[$index] @() }
    catch { Write-Warning $_.Exception.Message }
}
