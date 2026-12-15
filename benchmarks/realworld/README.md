# RealWorld (Conduit) backend in Dens

Backend completo della specifica [RealWorld](https://github.com/gothinkster/realworld) in Dens, più le due baseline usate per il confronto:

- [`examples/realworld/`](../../examples/realworld/) — Dens (`01_model` … `05_server`, test inline in `06_test.dens`)
- `benchmarks/realworld_go/` — stessa API in Go (solo stdlib)
- `benchmarks/realworld_fastapi/` — stessa API in FastAPI

Tutte e tre passano la suite ufficiale RealWorld 157/157 (`API_SUITE_RESULT.md`). Stato in memoria.

```
dens build examples/realworld                       # test inline + binario
PORT=8000 JWT_SECRET=... .dens_build/realworld/realworld
HOST=http://localhost:8000 benchmarks/realworld/bench/run_api_suite.sh
python benchmarks/realworld/bench/run_benchmark.py --dens bin/dens.exe --fastapi-ref <clone di nsidnev/fastapi-realworld-example-app>
```

Risultati: `bench/REALWORLD_BENCHMARK_REPORT.md`. Cosa è stato aggiunto al linguaggio e cosa manca: `GAPS.md`.
