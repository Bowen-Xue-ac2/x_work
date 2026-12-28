$client = Join-Path $env:LOCALAPPDATA 'Programs\X_work\x_task.exe'
& $client @args
exit $LASTEXITCODE
