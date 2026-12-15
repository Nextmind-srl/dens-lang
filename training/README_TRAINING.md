# Come Istruire un Modello Locale su Dens (`dens-coder-7b`)

Questa cartella contiene la pipeline completa per insegnare il linguaggio **Dens (`v0.3`)** a un modello locale su Ollama (es. `Qwen2.5-Coder-7B`), riducendo il System Prompt da **~1.565 token a ~24 token**.

---

## Come funziona davvero sotto il cofano (spiegato semplice)

Un LLM come `Qwen2.5-Coder-7B` ha **7,6 miliardi di pesi** (numeri in matrice) già addestrati su miliardi di righe di Go, Python, Java, TypeScript. Per questo se gli dici `"Scrivi in Go"` lo sa già fare senza manuale. **Non ha mai visto Dens**, quindi oggi dobbiamo passargli il manuale nel contesto ad ogni chiamata.

Per farglielo imparare **nei pesi** senza spendere migliaia di euro di GPU si usa **QLoRA (Quantized Low-Rank Adaptation)**:
1. **Congeli il modello base in 4-bit** (~4,7 GB → entra nella memoria di una sola GPU da 8–16 GB).
2. **Aggiungi piccoli "adattatori" LoRA** (~1% dei parametri totali, matrici di rango `r=16` attaccate ai layer di attenzione): solo questi vengono aggiornati durante l'addestramento.
3. **Lo nutri con un Dataset *Compiler-Verified*** (`training/dens_dataset.jsonl`): centinaia di coppie `(requisito -> codice .dens)` che abbiamo **verificato col compilatore `dens test`**. Poiché Dens ha una grammatica piccola e regolare e si appoggia ai concetti di Go che Qwen conosce già, **bastano 300–1.000 esempi puliti e 3 epoche** (~20 minuti su GPU)!
4. **Fondi LoRA + modello base ed esporti in GGUF (`Q4_K_M`)** → lo carichi in Ollama con `ollama create dens-coder-7b`. Da quel momento parla Dens nativamente con un system prompt di 1 riga!

---

## Passo 1 — Genera / Espandi il Dataset Verificato (`$0`)

```powershell
# Genera 240+ esempi multi-dominio su tutte le 8 famiglie Dens v0.3 e verifica col compilatore
python training/gen_dens_dataset.py --count 240 --verify-sample 8

# (Opzionale) Espandi con self-play Ollama locale (Rejection Sampling: tiene solo chi passa `dens test`)
python training/gen_dens_dataset.py --mode ollama --model qwen2.5-coder:7b --count 30 --out training/dens_selfplay.jsonl
```

**Riutilizzo futuro:** il file `training/dens_dataset.jsonl` è **indipendente dal modello**. Quando uscirà `Qwen3.5-Coder`, `DeepSeek-Coder-V3` o `Gemma-4`, ti basterà rilanciare il Passo 2 con `--base-model <nuovo_modello>` sullo stesso `.jsonl`.

---

## Passo 2 — Addestra i Pesi con QLoRA (`dens-coder-7b`)

### Opzione A (Consigliata — Gratis in ~20 min su Google Colab GPU T4 16 GB)
1. Apri [Google Colab](https://colab.research.google.com/), imposta **Runtime → Cambia tipo di runtime → GPU T4**.
2. Carica `training/dens_dataset.jsonl` e `training/train_qlora.py`.
3. Esegui in una cella:
   ```bash
   pip install -q unsloth datasets trl
   python train_qlora.py --dataset dens_dataset.jsonl --epochs 3
   ```
4. Scarica `training/outputs/dens_coder_7b/unsloth.Q4_K_M.gguf` dentro `training/outputs/dens_coder_7b/` sul tuo PC.
5. Importalo in Ollama:
   ```powershell
   & "$env:LOCALAPPDATA\Programs\Ollama\ollama.exe" create dens-coder-7b -f training/Modelfile.gguf
   ```

### Opzione B (100% Locale sulla tua RTX 4060 8 GB)
Richiede un virtualenv dedicato con Python 3.11/3.12 + PyTorch CUDA:
```powershell
pip install unsloth datasets trl
python training/train_qlora.py --dataset training/dens_dataset.jsonl --epochs 3 --max-seq-len 3072
```

---

## Passo 3 — Uso Immediato Senza Training (`dens-qwen-7b` con KV-Cache + `num_ctx 8192`)

Prima ancora di lanciare QLoRA, puoi usare subito `dens-qwen-7b` (creato da `training/Modelfile.kvcache`), che fissa `num_ctx 8192` (risolvendo il troncamento a 4096 di Ollama) e mantiene il manuale in KV-cache VRAM tra una chiamata e l'altra:
```powershell
& "$env:LOCALAPPDATA\Programs\Ollama\ollama.exe" create dens-qwen-7b -f training/Modelfile.kvcache
```
