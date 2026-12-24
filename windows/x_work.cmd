@echo off
setlocal DisableDelayedExpansion
pwsh.exe -NoLogo -NoProfile -File "%~dp0x_work.ps1" %*
exit /b %ERRORLEVEL%
