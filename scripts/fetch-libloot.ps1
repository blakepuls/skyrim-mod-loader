# Re-vendors the prebuilt libloot used by the sml-loot.exe sort sidecar.
# Run from the repo root:  pwsh scripts/fetch-libloot.ps1
#
# Keep $version in sync with internal/loot/masterlist.go's masterlistBranch
# (the masterlist syntax branch must match the libloot release's minor version,
# e.g. libloot 0.29.x  ->  masterlist branch v0.29).
param(
  [string]$version = "0.29.5"
)
$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$dst = Join-Path $repoRoot "vfs\third_party\libloot"
$tmp = Join-Path $env:TEMP "libloot-fetch"
$archive = Join-Path $tmp "libloot-$version-win64.7z"
$url = "https://github.com/loot/libloot/releases/download/$version/libloot-$version-win64.7z"

New-Item -ItemType Directory -Force -Path $tmp | Out-Null
Write-Host "Downloading $url"
Invoke-WebRequest -Uri $url -OutFile $archive -Headers @{ 'User-Agent' = 'sml' }

$sevenZip = @(
  "C:\Program Files\7-Zip\7z.exe",
  "C:\Program Files (x86)\7-Zip\7z.exe"
) | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $sevenZip) { throw "7-Zip not found; install it or extract $archive manually." }

& $sevenZip x $archive "-o$tmp\extracted" -y | Out-Null
$src = Join-Path $tmp "extracted\libloot-$version-win64"

# Vendor only the headers, import lib, and runtime DLL (skip the ~28MB .pdb).
New-Item -ItemType Directory -Force -Path "$dst\include", "$dst\lib", "$dst\bin" | Out-Null
Remove-Item -Recurse -Force "$dst\include\*" -ErrorAction SilentlyContinue
Copy-Item -Recurse -Force "$src\include\*" "$dst\include\"
Copy-Item -Force "$src\lib\libloot.lib" "$dst\lib\"
Copy-Item -Force "$src\bin\libloot.dll" "$dst\bin\"

Write-Host "Vendored libloot $version into $dst"
