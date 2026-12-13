---
title: Convert safetensors models and LoRAs to GGUF
summary: Turn a Hugging Face model or LoRA that only comes as .safetensors into GGUF files with argos-convert, from Models -> Convert.
category: guides
tags: [convert, safetensors, gguf, quantize, llama-quantize, convert_hf_to_gguf, convert_lora_to_gguf, lora, huggingface]
config_keys: [models.*.cmd]
updated: 2026-12-13
---

# Convert safetensors models and LoRAs to GGUF

llama-server only loads GGUF. Many models and most LoRAs on Hugging Face only
come as `.safetensors`. **Models → Convert** turns them into GGUF files in the
models folder, where Argos picks them up like any download.

Argos does not convert by itself: the scripts need torch and transformers,
several GB. A small container next to it, **argos-convert**
(`docker/convert`), does the work. It is built from your llama.cpp fork at a
pinned commit, so the files match the llama-server that runs them. It is CPU
only.

## Set it up

```bash
export ARGOS_CONVERT_TOKEN=$(openssl rand -hex 24)
MODELS_DIR=/mnt/user/models docker compose -f docker/convert/docker-compose.yml up -d --build
```

It must mount the **same models folder** as Argos (`/app/models`). Then in
Argos: Models → Convert → Converter: `http://argos-convert:8190` and the same
token (or set `ARGOS_CONVERT_URL` and `ARGOS_CONVERT_TOKEN` on Argos).

## Use it

- **From Hugging Face:** paste `org/name`, press Check. Argos says whether it
  is a model or a LoRA, how much it downloads and, for a LoRA, which model it
  was made for. Pick the quants (Q4_K_M by default) and Convert. A
  safetensors-only repo also gets a **Convert to GGUF…** button under
  Models → Download and in Find LoRAs.
- **From a folder here:** any folder in the models folder with `config.json`
  (a model) or `adapter_config.json` (a LoRA) beside its `.safetensors`. The
  folder is kept.

What happens: Argos downloads the weights, configs and tokenizer (no pickle
`.bin`/`.pth`, no subfolders) into the hidden `.convert/` folder. argos-convert
runs `convert_hf_to_gguf.py` to F16, `llama-quantize` to each quant you picked,
then removes the F16 file and the download. A model lands in
`<name>-GGUF/`. A LoRA is converted with its base model's config (Argos
downloads only the config, not the weights) and lands in `loras/<name>/`,
where the LoRAs tab lists it with its card text.

## What goes wrong

- **"not answering" / "wrong or missing token"**: the address or token in
  Convert does not match the container's `CONVERT_TOKEN`.
- **"not enough free disk"**: a model needs about twice its download size free
  while it works (an 8B model about 16 GB).
- **`... failed (exit 1)` with a Python error**: the architecture or tokenizer
  is new or unusual and this llama.cpp cannot convert it yet. Rebuild
  argos-convert with a newer `LLAMA_REF` (and llama-server from the same
  commit). The Log button shows the whole output.
- **Gated repos** (Llama, Gemma) need an HF token under Settings → Downloads,
  also for a LoRA whose base model is gated.
- A failed download keeps its files in `.convert/` for the next try; delete
  the folder to free the space.
- Low-bit quants (Q3, Q2) come out a little worse than ones made with an
  importance matrix (bartowski, unsloth). Prefer their GGUFs when they exist.
