---
title: Train a LoRA (Models -> Train)
summary: Make a LoRA from your own conversations (Overseer's training set or a .jsonl file) on one MI50 with the argos-train container; it lands in Models -> LoRAs.
category: guides
tags: [lora, train, fine-tune, finetune, peft, overseer, gemma-4, argos-train, gfx906, mi50, training]
updated: 2027-01-01
---

# Train a LoRA (Models -> Train)

**Models -> Train** turns your own conversations into a LoRA: a small file
that makes one model answer the way your house does. The finished LoRA goes
into `models/loras/house/<name>.gguf`, shows up in **Models -> LoRAs** with a
note on what it was trained on, and loads like any other LoRA (the Builder's
LoRAs card).

Training runs in its own container, `argos-train` (`docker/train/`). Argos
never trains by itself: only the **Train** button starts a run, and only
while **Training allowed** is on.

## Set it up

1. Pick a key and give it to both containers:
   - `ARGOS_TRAIN_KEY=<random>` in Argos's environment;
   - the same value as `ARGOS_TRAIN_KEY` when you start argos-train.
2. Start the trainer on the same Docker network as Argos, with the same models
   folder:

   ```sh
   ARGOS_TRAIN_KEY=... MODELS_DIR=/mnt/user/models RENDER_GID=$(stat -c %g /dev/dri/renderD128) \
     docker compose -f docker/train/docker-compose.yml up -d --build
   ```

3. In **Models -> Train -> Settings**, check the address
   (`http://argos-train:8196`). For Overseer's data, set its address
   (`http://overseer:8099`) and put a read token in `OVERSEER_TOKEN` in
   Argos's environment:
   `docker exec overseer /overseer token add argos read`.
4. Turn on **Training allowed** once the card's cooling can take hours at
   full load.

## More than one training node

`argos-train` is the built-in node, named `argos`. **Settings -> More training
nodes** adds others, one per line:

```
second http://argos-train-2:8196 ARGOS_TRAIN_KEY
bigpc http://192.0.2.10:8196 BIGPC_TRAIN_KEY remote
```

Training nodes also show on the **Nodes** page, with whether each one answers.

Each node is a service with the same API as `argos-train`, and needs the same
models folder so the LoRA shows up here. Pick the node next to **Card**, or
send `"node"` to `POST /api/train/start`. Mark a node `remote` if it is on
another PC: Argos then leaves this machine's card alone. Two nodes on this
machine cannot train on the same card at the same time.

## The Unsloth node

`argos-train-unsloth` is a second node that trains with
[Unsloth](https://github.com/unslothai/unsloth). The data, the heat pause and
the LoRA output are the same as `argos-train`.

```sh
docker compose -f docker/train/docker-compose.yml build argos-train
ARGOS_TRAIN_KEY=... docker compose -f docker/train/docker-compose.yml \
  --profile unsloth up -d --build argos-train-unsloth
```

Then add `unsloth http://argos-train-unsloth:8196 ARGOS_TRAIN_KEY` under
**More training nodes**. This image has not been built or run on a MI50 yet:
do a short run first. Unsloth picks the layers itself, so check that a LoRA
from this node loads before you rely on it. It trains in 16-bit: 4-bit needs
`bitsandbytes`, which has no ready-made gfx906 build.

## A run

- **Conversations:** **From Overseer** fetches its SFT set (personal data
  taken out, judged when it has a decision model). **Only this source**
  narrows it, for example `faith` for FAITH's own chats. **From a file**
  takes a `.jsonl` in the same format: `{"messages": [...]}` per line, in
  OpenAI's format.
- **What is learned:** only assistant turns, and only those marked
  `"weight": 1` (or with no weight). Prompts and tool output are context.
- **Base model:** a Hugging Face repo. Its safetensors are downloaded once
  into `models/hf/<repo>/`. The default is `google/gemma-4-12B-it`: vision and
  audio in, about 10 GB served at Q4 with its mmproj. Vision models train
  their text side only, so the model's mmproj still works with the LoRA.
- **Card:** the GPU number. With **Unload the models on that card first** on,
  Argos unloads what the scheduler placed there (needs the VRAM pool). While
  training, the pool sees the card's memory and compute as taken by someone
  else and places models on other cards first.
- **Heat:** the run pauses between steps above **Pause above** (85 °C by
  default) and goes on 10 °C lower.
- **Stop** ends the run after the current step. Nothing is saved.

Settings: rank 16, 2 passes, learning rate 1e-4, context 2048 tokens and 8
conversations per step are a sensible start. Training is in fp16 because the
MI50 has no bf16 hardware.

## What goes wrong

- **"Training is switched off"**: turn on **Training allowed**.
- **"argos-train isn't answering"**: the container is not running, or is on
  another network. `docker logs argos-train`.
- **"No trainer key"** or **401**: `ARGOS_TRAIN_KEY` differs between the two
  containers, or is missing in Argos.
- **"the card ran out of memory"**: Gemma 4 12B needs most of a 32 GB card.
  Lower **Context**, free the card, or use `google/gemma-4-E4B-it`.
- **Download fails with 401 or 429**: a gated model or Hugging Face's rate
  limit. Set `HF_TOKEN` for argos-train.
- **"a LoRA named … is already there"**: pick another name, or delete the old
  one in **Models -> LoRAs**.
- **The LoRA changes nothing**: too few conversations, or too few passes.
  Overseer's **Ready to train?** graph says how many it has. A few hundred
  good conversations is the least that shows.
- **Axolotl** is not used: it doesn't support the MI50 (gfx906). `argos-train`
  uses Hugging Face PEFT on mixa3607's gfx906 PyTorch build.
