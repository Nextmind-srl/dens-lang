# Build Universal Dens CLI binaries for Windows, Linux, and macOS (100% Pure Go, Zero CGo!)
$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "0"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
New-Item -ItemType Directory -Force -Path "$root\bin" | Out-Null

$targets = @(
    @{ OS="windows"; ARCH="amd64"; OUT="bin\dens.exe" },
    @{ OS="linux";   ARCH="amd64"; OUT="bin\dens-linux-amd64" },
    @{ OS="linux";   ARCH="arm64"; OUT="bin\dens-linux-arm64" },
    @{ OS="darwin";  ARCH="amd64"; OUT="bin\dens-darwin-amd64" },
    @{ OS="darwin";  ARCH="arm64"; OUT="bin\dens-darwin-arm64" }
)

foreach ($t in $targets) {
    $env:GOOS = $t.OS
    $env:GOARCH = $t.ARCH
    Write-Host "Building $($t.OUT) ($($t.OS)/$($t.ARCH))..."
    go build -ldflags="-s -w" -o $t.OUT ./cmd/dens
}
$env:GOOS = ""
$env:GOARCH = ""
Get-ChildItem "$root\bin" | Select-Object Name, @{N="SizeMB";E={[math]::Round($_.Length/1MB,2)}}
Write-Host "ALL UNIVERSAL BINARIES BUILT SUCCESSFULLY!"
