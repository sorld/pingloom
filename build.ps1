param([switch]$Setup)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
function Confirm-PingloomStep([string]$Name) {
    if ($LASTEXITCODE -ne 0) { throw "Failed step - $Name" }
}

# Сборка WebAssembly и интерфейса выполняется до go build из-за go:embed.
$env:CARGO_TARGET_DIR = Join-Path $PSScriptRoot 'engine\target'
cargo build --manifest-path engine/Cargo.toml --release --locked --target wasm32-unknown-unknown
Confirm-PingloomStep 'Rust'
Copy-Item 'engine\target\wasm32-unknown-unknown\release\pingloom_metrics.wasm' 'ui\metrics.wasm' -Force
New-Item -ItemType Directory -Force -Path 'dist' | Out-Null
if (Get-Command windres.exe -ErrorAction SilentlyContinue) {
    windres.exe -F pe-x86-64 -i packaging/pingloom.rc -O coff -o icon_windows_amd64.syso
    Confirm-PingloomStep 'Icon'
}
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui' -o dist/Pingloom.exe .
Confirm-PingloomStep 'Go'
Get-FileHash 'dist/Pingloom.exe' -Algorithm SHA256

if ($Setup) {
    $compiler = $env:ISCC
    if (-not $compiler) { $compiler = (Get-Command ISCC.exe -ErrorAction Stop).Source }
    $version = (Get-Item 'dist\Pingloom.exe').VersionInfo.ProductVersion
    if ($version -notmatch '^\d+\.\d+\.\d+$') { throw 'Required: windres.exe and valid product version' }
    & $compiler 'packaging\setup.iss'
    Confirm-PingloomStep 'Inno Setup'
    $file = "Pingloom-$version-Setup-x64.exe"
    $hash = (Get-FileHash "dist\$file" -Algorithm SHA256).Hash.ToLowerInvariant()
    "$hash  $file" | Set-Content "dist\$file.sha256" -Encoding ascii
    Write-Host "$file  $hash"
}
