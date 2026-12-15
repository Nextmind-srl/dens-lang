# Dens v0.6 dataset — come istruire il modello (punto 3)

Dataset: `dens_dataset_v06.jsonl` (996 train) + `dens_dataset_v06_eval.jsonl` (52 eval).
Ogni esempio è verificato con `dens test`, senza `if`/`switch`/`var`, e non contiene nulla di H01–H06
(nomi di funzione, titoli, testi di specifica: 0 contaminati su 1800 candidati).

Mix: 561 production, 252 with_tests, 235 repair. Costrutti: FAIL (486 esempi), FSM (259), guard assignment (98),
`+=` (52), `fold` (47), `TX { }` (41), `par` (37), `R cond =>` (31), `loop(` (10).

## Colab (T4)

```
!pip install -q unsloth datasets trl
!python /content/train_qlora.py --dataset /content/dens_dataset_v06.jsonl \
    --eval-dataset /content/dens_dataset_v06_eval.jsonl \
    --base-model unsloth/Qwen2.5-Coder-14B-Instruct-bnb-4bit \
    --name dens-coder-14b-v06 --epochs 2 --lr 1.5e-4 --gguf-quant q4_k_m \
    --drive-dir /content/drive/MyDrive/dens_models
```

Per il 7B: `--base-model unsloth/Qwen2.5-Coder-7B-Instruct-bnb-4bit --gguf-quant q6_k --name dens-coder-7b-v06`.
Parti SEMPRE dal modello base, non dal v04/v05 già addestrato.

## Ollama

`ollama create dens-coder-v06 -f training/Modelfile.v06` (cambia `FROM` col nome del gguf).
Il SYSTEM del Modelfile è identico al `SYSTEM_PROMPT` del generatore e a `nativeRules` dell'harness (modalità `dens_native`):
se ne cambi uno, cambia anche gli altri e rigenera.

## Confronto con il base

Lancia H01–H06 in `dens_native` (nuovo modello) e `dens_strict`/`dens_few_shot` sul modello base (es. `qwen2.5-coder:14b`).
H01–H06 non sono nel training: il confronto è pulito. Metriche da guardare: pass al primo tentativo, % Dens, token di output.

## Rigenerare

```
python gen_dens_dataset_v06.py --dens ../bin/dens.exe --harnesses ../benchmarks/harnesses \
    --helpdev ../docs/HELPDEV.md --out dens_dataset_v06.jsonl --n 1800 --workers 4 --seed 11
```
Se cambi il manuale o HELPDEV, rigenera: HELPDEV entra nel system dei record `repair`.
