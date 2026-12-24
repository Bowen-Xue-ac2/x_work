# PowerShell launcher. Use the installed wrappers so each client keeps its own startup settings.
$bin = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps'
$apps = @(
    @{Name='x_mail';   File='x_mail.ps1';   Keys='1','mail','mail_x'; Label='Inbox';       Color='78;201;176'}
    @{Name='x_slack';  File='x_slack.ps1';  Keys='2','slack';         Label='Chat';        Color='198;160;255'}
    @{Name='x_notion'; File='x_notion.ps1'; Keys='3','notion';        Label='Notes';       Color='156;220;254'}
    @{Name='x_vpn';    File='x_vpn.cmd';    Keys='4','vpn','vpn_x';   Label='VPN control'; Color='255;213;128'; LegacyFile='vpn_x.cmd'}
    @{Name='x_git';    File='x_git.ps1';    Keys='5','git','github';  Label='GitHub';      Color='244;135;113'}
    @{Name='x_chat';   File='x_chat.ps1';   Keys='6','chat','wechat','weixin','wx'; Label='WeChat'; Color='72;211;143'}
)

function Start-XWorkClient($app, $clientArgs) {
    $path = Join-Path $bin $app.File
    if ($app.ContainsKey('LegacyFile') -and -not (Test-Path -LiteralPath $path -PathType Leaf)) {
        $path = Join-Path $bin $app.LegacyFile
    }
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Missing launcher: $path"
    }
    & $path @clientArgs
}

$plain = $args.Count -gt 0 -and $args[0] -eq '--no-color'
if ($args.Count -gt 0 -and -not $plain) {
    $choice = $args[0]
    if ($choice -in '--help','-h','help') {
        'x_work [--no-color | --list | CLIENT [ARGS...]]'
        'Select by number or name. Examples: x_work mail_x, x_work notion --demo, x_work chat'
        return
    }
    if ($choice -ne '--list') {
        foreach ($app in $apps) {
            if ($choice -eq $app.Name -or $choice -in $app.Keys) {
                Start-XWorkClient $app @($args | Select-Object -Skip 1)
                exit $LASTEXITCODE
            }
        }
        Write-Error 'Unknown client. Run x_work --list.'
        exit 2
    }
}

$interactive = -not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected -and '--list' -notin $args
$vt = $interactive -and $Host.UI.SupportsVirtualTerminal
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
        '  ' + (Format-XWorkText '78;201;176' 'X_WORK') + '   /   Choose a client'
        ''
        for ($i = 0; $i -lt $apps.Count; $i++) {
            $app = $apps[$i]
            $mark = if ($interactive -and $i -eq $index) { '>' } else { ' ' }
            $name = Format-XWorkText $app.Color ('{0}  {1,-10}' -f ($i+1), $app.Name)
            "  $mark  $name  $($app.Label)"
        }
        ''
        if ($interactive) { "  Up/Down  Enter  |  1-$($apps.Count)  |  Q quit" }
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
    if ($key.KeyChar -match '^[1-9]$' -and [int][string]$key.KeyChar -le $apps.Count) { $index = [int][string]$key.KeyChar - 1 }
    elseif ($key.Key -ne 'Enter') { continue }
    $redraw = $false
    try { Start-XWorkClient $apps[$index] @() }
    catch { Write-Warning $_.Exception.Message }
}
