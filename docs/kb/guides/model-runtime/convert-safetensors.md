---
title: Convert safetensors models and LoRAs to GGUF
summary: Turn a Hugging Face model or LoRA that only comes as .safetensors into GGUF files inside Argos with the converter add-on, from Models -> Convert.
category: guides
tags: [convert, safetensors, gguf, quantize, llama-quantize, convert_hf_to_gguf, convert_lora_to_gguf, lora, huggingface]
config_keys: [models.*.cmd]
updated: 2026-12-15
---

# Convert safetensors models and LoRAs to GGUF

llama-server only loads GGUF. Many models and most LoRAs on Hugging Face only
come as `.safetensors`. **Models → Convert** turns them into GGUF files in the
models folder, where Argos picks them up like any download.

Argos converts inside its own container with the **GGUF converter** add-on.
It uses llama.cpp's convert scripts and `llama-quantize` from Wizard's
mx-llama.cpp fork at a pinned commit, so the files match the llama-server that
runs them. It is CPU only. There is no extra container.

## Install it

Models → Convert → **Install the converter**. It downloads the fork's source,
makes a Python 3.12 with PyTorch for the CPU and the fork's pinned packages
(about 1.5 GB), and builds `llama-quantize` (cmake and a C++ compiler are
apt-installed first when missing). It takes 2 to 15 minutes. Everything,
Python included, lands in `runners/convert`, so it survives an image rebuild.
The same add-on shows under Settings → Add-ons. If the tab says **half
installed**, press Install again.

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
`.bin`/`.pth`, no subfolders) into the hidden `.convert/` folder. The converter runs `convert_hf_to_gguf.py` to F16, `llama-quantize` to each quant you picked,
then removes the F16 file and the download. A model lands in
`<name>-GGUF/`. A LoRA is converted with its base model's config (Argos
downloads only the config, not the weights) and lands in `loras/<name>/`,
where the LoRAs tab lists it with its card text.

## When it fails

A failed job says why in plain words, with buttons:

- **Fix and retry**: shown when Argos knows the fix. Today that is a repo
  whose config gives a special token the id `-1` (`invalid value for special
  token type pad: -1`, common in test and old repos). Argos drops the bad id
  from the downloaded `config.json` / `generation_config.json` (keeping a
  `.orig` copy) and converts again without downloading again.
- **Retry**: the same job again, reusing what was downloaded.
- **Remove** (bin icon): forgets the job; for a failed one it also deletes its
  leftovers in `.convert/`.

**From a folder here** marks each folder **converted** (with its GGUF files)
or **not converted**. A converted folder gets **Delete safetensors**, which
only works while its GGUF files are still there.

## What goes wrong

- **"not installed"**: press Install. A failed install shows its log; the
  usual cause is no network to GitHub or PyPI.
- **"not enough free disk"**: a model needs about twice its download size free
  while it works (an 8B model about 16 GB).
- **"does not know this kind of model yet"**: the architecture is newer than
  this llama.cpp. Look for someone else's GGUF, or update the pinned commit
  (`CONVERT_REF` in `builder/src/runners.py`) together with llama-server.
- **"ran out of memory"**: conversion holds the model in RAM; close other big
  jobs and Retry.
- **Gated repos** (Llama, Gemma) need an HF token under Settings → Downloads,
  also for a LoRA whose base model is gated.
- Low-bit quants (Q3, Q2) come out a little worse than ones made with an
  importance matrix (bartowski, unsloth). Prefer their GGUFs when they exist.
