# Confronto Reale: Dens vs Go vs Java 25 vs Python 3.13
## Caso d'uso: Motore Enterprise FinTech Clearing, Antifrode, FX Cache & Riconciliazione

Tutti e 4 i programmi implementano la **stessa identica logica** (3 FSM, 10 modelli con `Validate()`, cache TTL 5m thread-safe, scoring antifrode, riconciliazione, worker pool 8 thread con retry/timeout, batching audit, 4 endpoint HTTP, 5 suite di test) e hanno superato il **100% dei test**.

### 1. Confronto Codice & Consumo Token AI

| Linguaggio | File | Righe | Caratteri | Token stimati | Risparmio Dens |
|---|---|---:|---:|---:|---:|
| **Dens (`.dens`)** | `04_enterprise_fintech_clearing.dens` | **177** | **10,435** | **2,609** | **Baseline** |
| **Python 3.13** | `clearing_engine.py` | 413 | 16,666 | 4,166 | **-37.4%** |
| **Java 25 LTS** | `ClearingEngine.java` | 321 | 18,051 | 4,513 | **-42.2%** |
| **Go 1.27 (nativo)** | `clearing.go` + `clearing_test.go` | 854 | 25,923 | 6,481 | **-59.7%** |

### 2. Confronto Prestazioni Reali (Test Suite + Stress Benchmark)

Carico di stress identico su tutti e 4:
1. **50.000** valutazioni antifrode complete (`evaluatePayment` con validazione + FX cache + scoring + fee)
2. **Riconciliazione** su **50.000 transazioni + 20.000 fatture** (70.000 record)
3. **4.000** operazioni di clearing in parallelo su **8 worker concorrenti** con retry/timeout

| Linguaggio / Runtime | Test Suite (ms) | 50k Antifrode (ms) | 70k Riconciliazione (ms) | 4k Parallelo 8W (ms) | **Totale Stress (ms)** | Velocità vs Dens/Go |
|---|---:|---:|---:|---:|---:|---:|
| **Dens → Go 1.27 Nativo** | **0,8 ms** *(processo: 20,9 ms)* | **9.22** | **6.48** | **2.91** | **18.61 ms** | **1,0× (Nativo)** |
| **Java 25 LTS (JVM)** | 42.36 *(cold: 196)* | 16.08 | 12.78 | 29.54 | **58.40 ms** | **3.14×** |
| **Python 3.13 (CPython)** | 1.18 *(cold: 938)* | 131.59 | 42.21 | 46.14 | **219.94 ms** | **11.8× più lento** |

![Confronto Dens vs Go vs Java vs Python](../../docs/assets/dens_vs_go_java_python.png)
