@echo off
setlocal DisableDelayedExpansion
"%LOCALAPPDATA%\Programs\X_work\x_slack.exe" %*
exit /b %ERRORLEVEL%
