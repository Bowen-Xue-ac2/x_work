@echo off
setlocal DisableDelayedExpansion
if not "%~1"=="" goto existing
pwsh.exe -NoProfile -NoLogo -File "%~dp0x_work.ps1" vpn
exit /b %errorlevel%
:existing
"%~dp0vpn_x.cmd" %*
