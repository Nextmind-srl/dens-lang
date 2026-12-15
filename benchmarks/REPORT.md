# Dens Benchmark Report (Verified Automated Run)

- **Generated:** 2026-12-14 08:07:10
- **Platform:** `windows/amd64` · Go `go1.27.4` · **100% Tests Passed**

| Scenario | `.dens` Lines | Generated Go Lines | Expansion | `.dens` Tokens | Go Tokens | Token Savings | Build + Test | Native Binary |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `01_worker_pool` | 19 | 124 | **1 : 6.5x** | 202 | 779 | **-74.1%** | 1943 ms | 4.53 MB |
| `02_order_fsm` | 34 | 205 | **1 : 6.0x** | 318 | 1280 | **-75.2%** | 1860 ms | 4.51 MB |
| `03_rest_service` | 29 | 163 | **1 : 5.6x** | 327 | 1147 | **-71.5%** | 2734 ms | 8.21 MB |
| `04_enterprise_fintech_clearing` | 177 | 985 | **1 : 5.6x** | 2608 | 8084 | **-67.7%** | 2849 ms | 8.29 MB |
| **TOTAL / AVG** | **259** | **1477** | **1 : 5.7x** | **3455** | **11290** | **-69.4%** | **100% PASS** | — |
