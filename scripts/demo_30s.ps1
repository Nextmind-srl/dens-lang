# Dens 30-second Terminal Demo (Windows PowerShell — ready for VHS / screen recording)
$ErrorActionPreference = "Stop"
Set-Location (Split-Path -Parent $PSScriptRoot)

Clear-Host
Write-Host "=== 1/4: Dens Source (benchmarks/01_worker_pool.dens) ===" -ForegroundColor Cyan
Get-Content benchmarks\01_worker_pool.dens
Start-Sleep -Seconds 3

Write-Host "`n=== 2/4: Transpile to Idiomatic Go (dens emit) ===" -ForegroundColor Cyan
$goCode = .\bin\dens.exe emit benchmarks\01_worker_pool.dens
Write-Host "Generated Go production lines: $($goCode.Count) (WaitGroup + channels + context.WithTimeout + retry backoff)" -ForegroundColor Green
Start-Sleep -Seconds 2

Write-Host "`n=== 3/4: Compile & Verify Native Binary (dens build) ===" -ForegroundColor Cyan
.\bin\dens.exe build benchmarks\01_worker_pool.dens
Start-Sleep -Seconds 2

Write-Host "`n=== 4/4: Full Automated Benchmark Suite (dens bench) ===" -ForegroundColor Cyan
.\bin\dens.exe bench benchmarks
