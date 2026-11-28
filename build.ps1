# Builds go-shell.exe and deploys it to C:\cmd\tool\go-shell.exe (override
# with -OutputDir). The bastion launches that file; the rz / sz tools it needs
# are provided by the same executable. On Linux and macOS the binary goes to
# ~/bin/go-shell instead.
#
# A session that is running during the build keeps its binary locked; Go then
# renames the old file to go-shell.exe~ and still writes the new one, which the
# next session picks up. The leftover is removed on the following build.
param(
    [string]$OutputDir = ''
)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$goos = (go env GOOS).Trim()
if ($goos -eq 'windows') {
    if (-not $OutputDir) { $OutputDir = 'C:\cmd\tool' }
    $exe = Join-Path $OutputDir 'go-shell.exe'
} else {
    if (-not $OutputDir) { $OutputDir = Join-Path $HOME 'bin' }
    $exe = Join-Path $OutputDir 'go-shell'
}

go test ./...
if ($LASTEXITCODE -ne 0) { throw 'tests failed' }

# Leftover from a session that was running during a previous build.
Remove-Item "$exe~" -Force -ErrorAction SilentlyContinue

New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

go build -trimpath -ldflags '-s -w' -o $exe .
if ($LASTEXITCODE -ne 0) { throw 'build failed' }

Write-Host ''
Write-Host "deployed to $exe"
Get-Item $exe | ForEach-Object {
    '{0,10:N0} KB  {1}' -f ($_.Length / 1KB), $_.LastWriteTime.ToString('HH:mm:ss')
}
if (Test-Path "$exe~") {
    Write-Host 'note: go-shell.exe~ is the binary of a session that is still running; it is removed on the next build.'
}
