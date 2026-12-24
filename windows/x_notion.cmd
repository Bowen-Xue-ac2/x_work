@echo off
setlocal DisableDelayedExpansion
"%LOCALAPPDATA%\Programs\X_work\x_notion.exe" %*
exit /b %ERRORLEVEL%
