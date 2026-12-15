#!/usr/bin/env python3
"""
Dens QLoRA Fine-Tuning Script (training/train_qlora.py) - v0.5
----------------------------------------------------------------
v0.5 changes: loss only on the assistant answer (train_on_responses_only), optional eval
set (dens_dataset_v05_eval.jsonl) with eval loss per epoch, configurable output name.
Trains a native Dens coder starting from (default)
`unsloth/Qwen2.5-Coder-14B-Instruct-bnb-4bit` on Google Colab T4 (16 GB VRAM),
exports GGUF (`q3_k_m` ~7.2 GB for 100% GPU fit on 8 GB RTX 4060, or `q4_k_m` ~9.0 GB),
and optionally copies the final GGUF directly to Google Drive so work is never lost.
"""

import argparse
import json
import shutil
from pathlib import Path


def main():
    ap = argparse.ArgumentParser(description="QLoRA fine-tuning for Dens v0.4 (14B) -> Ollama GGUF")
    ap.add_argument("--dataset", default="dens_dataset_v05.jsonl")
    ap.add_argument("--eval-dataset", default="", help="e.g. dens_dataset_v05_eval.jsonl (auto-detected next to --dataset)")
    ap.add_argument("--name", default="dens-coder-14b-v05", help="name of the exported .gguf on Drive")
    ap.add_argument("--full-text-loss", action="store_true", help="old v0.4 behaviour: loss on system+user+assistant")
    ap.add_argument("--base-model", default="unsloth/Qwen2.5-Coder-14B-Instruct-bnb-4bit")
    ap.add_argument("--epochs", type=int, default=2)
    ap.add_argument("--lr", type=float, default=1.5e-4)
    ap.add_argument("--max-seq-len", type=int, default=4096)
    ap.add_argument("--lora-r", type=int, default=16)
    ap.add_argument("--out-dir", default="/content/outputs/dens_coder_14b")
    ap.add_argument("--gguf-quant", default="q3_k_m", help="q3_k_m (~7.2GB, 100% GPU on 8GB RTX 4060) or q4_k_m (~9.0GB)")
    ap.add_argument("--drive-dir", default="", help="Optional Google Drive folder to auto-copy the final .gguf (e.g. /content/drive/MyDrive/dens_models)")
    ap.add_argument("--hf-repo", default="", help="Optional HuggingFace repo id for automatic GGUF upload (e.g. your-user/dens-coder-14b-v07-gguf)")
    ap.add_argument("--hf-token", default="", help="HuggingFace write token (used with --hf-repo)")
    ap.add_argument("--ckpt-dir", default="", help="Checkpoint folder, ideally on Drive (e.g. /content/drive/MyDrive/dens_ckpt). Defaults to --out-dir. Re-running the same command RESUMES from the last checkpoint.")
    ap.add_argument("--save-steps", type=int, default=25, help="save a checkpoint every N optimizer steps")
    ap.add_argument("--max-minutes", type=float, default=0, help="stop training cleanly after N minutes (e.g. 150 on free Colab), saving the adapter; 0 = no limit")
    ap.add_argument("--skip-gguf", action="store_true", help="save only the LoRA adapter (small); convert to GGUF later on a PC/with a paid session")
    args = ap.parse_args()

    from unsloth import FastLanguageModel, is_bfloat16_supported
    from datasets import Dataset
    from trl import SFTConfig, SFTTrainer

    print(f"[1/4] Loading base 4-bit model: {args.base_model}")
    model, tokenizer = FastLanguageModel.from_pretrained(
        model_name=args.base_model,
        max_seq_length=args.max_seq_len,
        dtype=None,
        load_in_4bit=True,
    )

    print(f"[2/4] Attaching LoRA adapters (r={args.lora_r}, alpha={args.lora_r * 2})")
    model = FastLanguageModel.get_peft_model(
        model,
        r=args.lora_r,
        target_modules=["q_proj", "k_proj", "v_proj", "o_proj", "gate_proj", "up_proj", "down_proj"],
        lora_alpha=args.lora_r * 2,
        lora_dropout=0.0,
        bias="none",
        use_gradient_checkpointing="unsloth",
        random_state=42,
    )

    def load_rows(path):
        rows = []
        with Path(path).open("r", encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                obj = json.loads(line)
                txt = tokenizer.apply_chat_template(obj["messages"], tokenize=False, add_generation_prompt=False)
                rows.append({"text": txt})
        return Dataset.from_list(rows)

    print(f"[3/4] Loading compiler-verified dataset: {args.dataset}")
    ds = load_rows(args.dataset)
    eval_path = args.eval_dataset or str(Path(args.dataset).with_name(Path(args.dataset).stem + "_eval.jsonl"))
    eval_ds = load_rows(eval_path) if Path(eval_path).exists() else None
    print(f"      Loaded {len(ds)} train examples" + (f", {len(eval_ds)} eval examples ({eval_path})." if eval_ds else ", no eval set."))

    from transformers import TrainerCallback

    class TimeLimit(TrainerCallback):
        def __init__(self, minutes):
            import time
            self.t0, self.limit = time.time(), minutes * 60
        def on_step_end(self, a, state, control, **kw):
            import time
            if self.limit and time.time() - self.t0 > self.limit:
                print(f"\n[time-limit] {args.max_minutes} min reached: saving checkpoint and stopping cleanly")
                control.should_save = True
                control.should_training_stop = True
            return control

    ckpt_dir = args.ckpt_dir or args.out_dir

    trainer = SFTTrainer(
        model=model,
        processing_class=tokenizer,
        train_dataset=ds,
        eval_dataset=eval_ds,
        callbacks=[TimeLimit(args.max_minutes)] if args.max_minutes else [],
        args=SFTConfig(
            dataset_text_field="text",
            max_length=args.max_seq_len,
            packing=False,
            per_device_train_batch_size=1,
            gradient_accumulation_steps=4,
            warmup_ratio=0.05,
            num_train_epochs=args.epochs,
            learning_rate=args.lr,
            logging_steps=5,
            eval_strategy="epoch" if eval_ds else "no",
            per_device_eval_batch_size=1,
            optim="adamw_8bit",
            weight_decay=0.01,
            lr_scheduler_type="cosine",
            fp16=not is_bfloat16_supported(),
            bf16=is_bfloat16_supported(),
            output_dir=ckpt_dir,
            save_strategy="steps",
            save_steps=args.save_steps,
            save_total_limit=2,
            report_to="none",
            seed=42,
        ),
    )
    if not args.full_text_loss:
        # Learn to WRITE Dens answers, not to reproduce our prompts: mask system+user tokens.
        from unsloth.chat_templates import train_on_responses_only
        trainer = train_on_responses_only(
            trainer,
            instruction_part="<|im_start|>user\n",
            response_part="<|im_start|>assistant\n",
        )
    last = None
    if Path(ckpt_dir).exists():
        cks = sorted(Path(ckpt_dir).glob("checkpoint-*"), key=lambda q: int(q.name.split("-")[-1]))
        last = str(cks[-1]) if cks else None
    print(f"      Resuming from {last}" if last else "      Starting from scratch")
    trainer.train(resume_from_checkpoint=last)

    # Save the small LoRA adapter IMMEDIATELY (before the heavy GGUF step), so the training is never lost
    adapter_dir = Path(ckpt_dir) / "adapter_final"
    model.save_pretrained(str(adapter_dir))
    tokenizer.save_pretrained(str(adapter_dir))
    print(f"✅ LoRA adapter saved: {adapter_dir}")
    if args.hf_repo and args.hf_token:
        try:
            from huggingface_hub import HfApi
            api = HfApi(token=args.hf_token)
            api.create_repo(repo_id=args.hf_repo + "-lora", repo_type="model", exist_ok=True)
            api.upload_folder(folder_path=str(adapter_dir), repo_id=args.hf_repo + "-lora", repo_type="model")
            print(f"✅ ADAPTER UPLOADED: {args.hf_repo}-lora")
        except Exception as e:
            print("adapter upload failed (non fatal):", e)
    if args.skip_gguf:
        print("--skip-gguf: stop here. Adapter is in", adapter_dir)
        return

    print(f"[4/4] Exporting merged GGUF ({args.gguf_quant}) for Ollama -> {args.out_dir}")
    model.save_pretrained_gguf(args.out_dir, tokenizer, quantization_method=args.gguf_quant)

    gguf_dir = Path(args.out_dir + "_gguf")
    ggufs = sorted(gguf_dir.glob("*.gguf")) if gguf_dir.exists() else []
    print("\nGenerated GGUF files:", [str(p) for p in ggufs])

    if args.drive_dir and ggufs:
        dst = Path(args.drive_dir)
        dst.mkdir(parents=True, exist_ok=True)
        for p in ggufs:
            if "F16" in p.name.upper():
                continue
            target = dst / f"{args.name}-{args.gguf_quant}.gguf"
            print(f"Copying {p} -> {target} ...")
            shutil.copy2(p, target)
            print(f"✅ SAVED SAFELY TO GOOGLE DRIVE: {target}")

    if args.hf_repo and args.hf_token and ggufs:
        from huggingface_hub import HfApi
        api = HfApi(token=args.hf_token)
        api.create_repo(repo_id=args.hf_repo, repo_type="model", exist_ok=True)
        for p in ggufs:
            if "F16" in p.name.upper():
                continue
            fname = f"{args.name}-{args.gguf_quant}.gguf"
            print(f"Uploading {p} -> https://huggingface.co/{args.hf_repo}/blob/main/{fname} ...")
            api.upload_file(path_or_fileobj=str(p), path_in_repo=fname, repo_id=args.hf_repo, repo_type="model")
            print(f"✅ UPLOADED TO HUGGINGFACE: {args.hf_repo}/{fname}")

    print("\nDONE! Import locally into Ollama with:")
    print(f"  ollama create {args.name} -f training/Modelfile.v05")


if __name__ == "__main__":
    main()
