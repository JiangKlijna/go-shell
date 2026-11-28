# Regenerates the program icon from assets/go-shell.svg:
#
#   assets/go-shell.svg --(tools/mkicon)--> assets/go-shell.ico --(go-winres)--> rsrc_windows_amd64.syso
#
# The .syso sits in the project root, where `go build` links it into
# go-shell.exe automatically. Run build.ps1 afterwards to deploy.
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

Push-Location tools\mkicon
go run . ..\..\assets\go-shell.svg ..\..\assets\go-shell.ico
if ($LASTEXITCODE -ne 0) { throw 'mkicon failed' }
Pop-Location

go run github.com/tc-hib/go-winres@latest make --arch amd64
if ($LASTEXITCODE -ne 0) { throw 'go-winres failed' }

Get-Item assets\go-shell.ico, rsrc_windows_amd64.syso | ForEach-Object {
    '{0,-30} {1,8:N0} KB' -f $_.Name, ($_.Length / 1KB)
}
