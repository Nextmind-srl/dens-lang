#!/usr/bin/env python3
"""Passo 2 (breve, ~15-25 min): adattatore LoRA salvato da train_qlora.py -> GGUF.
Uso in Colab (dopo aver montato Drive):
  python export_gguf.py --adapter /content/drive/MyDrive/dens_ckpt/adapter_final \
      --name dens-coder-7b-v07 --quant q6_k --drive-dir /content/drive/MyDrive/dens_models
"""
import argparse, shutil
from pathlib import Path

ap = argparse.ArgumentParser()
ap.add_argument("--adapter", required=True)
ap.add_argument("--name", default="dens-coder-7b-v07")
ap.add_argument("--quant", default="q6_k", help="7B: q6_k (~6.3GB) o q5_k_m; 14B: q3_k_m")
ap.add_argument("--max-seq-len", type=int, default=2048)
ap.add_argument("--out-dir", default="/content/gguf_out")
ap.add_argument("--drive-dir", default="")
a = ap.parse_args()

from unsloth import FastLanguageModel
model, tok = FastLanguageModel.from_pretrained(model_name=a.adapter, max_seq_length=a.max_seq_len, load_in_4bit=True)
model.save_pretrained_gguf(a.out_dir, tok, quantization_method=a.quant)
files = [p for p in Path(a.out_dir + "_gguf").glob("*.gguf") if "F16" not in p.name.upper()] or list(Path(a.out_dir).glob("*.gguf"))
print("GGUF:", files)
if a.drive_dir:
    Path(a.drive_dir).mkdir(parents=True, exist_ok=True)
    for p in files:
        t = Path(a.drive_dir) / f"{a.name}-{a.quant}.gguf"
        shutil.copy2(p, t); print("SALVATO SU DRIVE:", t)
