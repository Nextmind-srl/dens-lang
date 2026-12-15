# Colab gratuito: addestramento a riprese (7B)

Ogni blocco = una cella. Se la sessione si disconnette: riapri, riesegui TUTTE le celle, il training riparte dall'ultimo checkpoint su Drive.
Tieni la scheda Colab aperta e in primo piano. Runtime > Cambia tipo di runtime > GPU T4.

## Cella 1 - Drive + cartella di lavoro
```python
from google.colab import drive
drive.mount('/content/drive')
!mkdir -p /content/drive/MyDrive/dens_ckpt /content/drive/MyDrive/dens_models /content/work
```
Poi carica in /content/work: train_qlora.py, export_gguf.py, dens_dataset_v07.jsonl, dens_dataset_v07_eval.jsonl
(oppure tienili su Drive in dens_work e usa `%cd` su quella cartella).

## Cella 2 - Installazione (come in TRAIN_V06.md)
```python
!pip install -q unsloth
```

## Cella 3 - Addestramento (si ferma da solo dopo 150 min)
```python
%cd /content/work
!python train_qlora.py \
  --base-model unsloth/Qwen2.5-Coder-7B-Instruct-bnb-4bit \
  --dataset dens_dataset_v07.jsonl \
  --max-seq-len 2048 --epochs 2 \
  --ckpt-dir /content/drive/MyDrive/dens_ckpt \
  --max-minutes 150 --skip-gguf
```
- Compare "Resuming from checkpoint-N": sta riprendendo. Compare "Starting from scratch": prima volta.
- FINITO quando stampa "LoRA adapter saved: .../adapter_final". Se si ferma per il limite di tempo
  (stampa "[time-limit]") NON c'e' adapter_final: rilancia la cella 3 nella sessione successiva.

## Cella 4 - GGUF (solo quando esiste adapter_final; ~20 min)
```python
!python export_gguf.py --adapter /content/drive/MyDrive/dens_ckpt/adapter_final \
  --name dens-coder-7b-v07 --quant q6_k --drive-dir /content/drive/MyDrive/dens_models
```

## Sul PC
Scarica da Drive `dens_models/dens-coder-7b-v07-q6_k.gguf` in training/, poi:
`ollama create dens-coder-7b-v07 -f training/Modelfile.v07` (cambia la riga FROM nel nome del file).
