# Runs a command in the development container, e.g.:
#   .\dev.ps1 make check test
#   .\dev.ps1 bash
$command = if ($args.Count -gt 0) { $args } else { @('bash') }
docker compose -f "$PSScriptRoot/compose.dev.yml" run --rm dev @command
exit $LASTEXITCODE
