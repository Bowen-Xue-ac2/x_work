$client = Join-Path $env:LOCALAPPDATA 'Programs\X_work\x_todo.exe'
if ($MyInvocation.ExpectingInput) { $input | & $client @args } else { & $client @args }
exit $LASTEXITCODE
