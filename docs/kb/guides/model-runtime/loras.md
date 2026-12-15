---
title: LoRA adapters
summary: Find, sort and describe LoRA GGUFs in the models folder, and add them to a profile with a strength from the Builder's LoRAs card.
category: guides
tags: [lora, adapter, lora-scaled, lora-init-without-apply, fine-tune, style, huggingface]
config_keys: [models.*.cmd, models.*.lora]
updated: 2026-12-15
---

# LoRA adapters

A LoRA is a small GGUF that changes how one kind of model answers: a style,
a skill or a character. llama-server never runs it alone; it is added onto a
model with `--lora-scaled FILE:STRENGTH`.

To make your own from your conversations, see
[Train a LoRA](train-loras.md) (Models -> Train).

## Where they live

Put LoRA `.gguf` files anywhere under the models folder (`loras/` is a good
place). Argos knows them by their header (`general.type` = `adapter`), not
their name, so they never show up as models in the model list.

**Models → LoRAs** lists them all:

- grouped by the model they were made for, by kind (architecture) or by folder,
  and sortable by name, size, date and how many profiles use them;
- **What it does**: your own note first, then the first paragraph of its
  Hugging Face card, then the description in its file. Edit with the pencil;
  **Read its card** fetches the card again.
- **Find LoRAs…** searches Hugging Face for GGUF LoRAs made for one of your
  models (Argos reads which repo the model was made from out of its file) or
  by words, shows each repo's card, and downloads into
  `models/loras/<repo>/`.
- **Rescan** picks up files you copied in by hand.

## Adding one to a profile

Builder → **LoRAs**: **Add LoRA**, pick from the drop-down, set the strength
(0 to 2; 1 is as trained). The drop-down puts LoRAs made for this model first,
then ones for the same kind of model. Ones for another kind are greyed out:
llama-server refuses them.

**Strength** is how much the LoRA changes the answers: 0 is off, 0.5 half the
change, 1 as trained, above 1 exaggerated (often worse), below 0 the other
way. The card shows it in words next to the slider and explains it under
*What does strength do?*. You can **stack** several LoRAs: their changes add
up and can fight, so start each around 0.5 to 0.8 when you use two or more.

The card writes one flag:

```yaml
models:
  llama-pirate:
    cmd: >
      llama-server --port ${PORT} -m /app/models/llama/Llama-3.1-8B-Instruct-Q4_K_M.gguf
      --lora-scaled /app/models/loras/pirate.gguf:0.7,/app/models/loras/sql.gguf:1
```

**Load switched off** adds `--lora-init-without-apply`. The model then
answers as if no LoRA were loaded, and an app turns one on per request with
`"lora": [{"id": 0, "scale": 1.0}]` in the chat request (ids follow the order
in the card).

## Several LoRA profiles on one model

Save each LoRA mix as its own profile of the same model, for example
`qwen--plain`, `qwen--pirate` and `qwen--story`. When profiles of one model
differ **only** in their LoRAs, Argos runs the model once:

- the first of them is the host; its command loads every LoRA the group
  uses, switched off (`--lora a.gguf --lora b.gguf --lora-init-without-apply`);
- every profile gets `lora.scales`, its strength for each of those LoRAs, and
  the others `lora.host`;
- a request for `qwen--pirate` runs on the host's process with
  `"lora": [{"id": 0, "scale": 0.7}, {"id": 1, "scale": 0}]`.

So an app (Hermes Studio, Open WebUI) lists three models, and switching
between them never unloads the model. Argos writes this itself; the generated
entries look like:

```yaml
models:
  qwen--plain:
    cmd: llama-server -m qwen.gguf -c 8192 --lora pirate.gguf --lora story.gguf --lora-init-without-apply
    lora: {scales: [0, 0]}
  qwen--pirate:
    cmd: llama-server -m qwen.gguf -c 8192 --lora pirate.gguf --lora story.gguf --lora-init-without-apply
    lora: {host: qwen--plain, scales: [0.7, 0]}
```

The profile decides the LoRAs: on these profiles Argos replaces any `lora`
field an app sends. A profile that differs in anything else (context size,
cache type, env, GPUs) is a separate process with its own LoRAs. A LoRA
profile alone (no sibling) keeps its own command.

Different LoRAs in one batch slow llama-server down a little, and a cached
prompt is not reused across LoRA mixes.

## What goes wrong

- **Model fails to load right after adding a LoRA**: it was made for another
  architecture, or the file moved. The card says "not found" or "won't load".
- **Garbage answers**: a "same kind of model" LoRA trained on a different
  model of that family. Lower the strength or use one made for this model.
- **Only safetensors in the repo**: llama-server loads LoRAs only as GGUF.
  Convert with llama.cpp's `convert_lora_to_gguf.py --base <original model>`.
- **Runs on another PC**: argos-node looks up each LoRA file in its own models
  folders by name, so copy the LoRAs there too.
- Picture LoRAs for ComfyUI are different files; see the ComfyUI guide.
