@echo off
setlocal DisableDelayedExpansion
"%LOCALAPPDATA%\Programs\X_work\x_task.exe" %*
exit /b %ERRORLEVEL%
