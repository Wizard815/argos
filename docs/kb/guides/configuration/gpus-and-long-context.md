---
title: Choosing GPUs and context in the Builder, and stretching it with RoPE
summary: The Builder's GPUs field writes HIP_VISIBLE_DEVICES or CUDA_VISIBLE_DEVICES for the picked cards; its VRAM card sets context from the KV table and can stretch a model to 1M with YaRN.
category: guides
tags: [gpu, hip_visible_devices, cuda_visible_devices, context, rope, yarn, vram, builder]
updated: 2026-10-25
---

# Choosing GPUs in the Builder

The Builder's settings have a **GPUs** field next to Context and GPU layers:

- **Auto**: no pin. The engine's pool puts the model on the card, or cards, with
  room; a `--split-mode tensor` or `row` model gets every card.
- **All**: every card Argos sees, written out (`0,1`). The pool spreads the model
  over all of them, even when one card would hold it.
- **GPU0, GPU1, ...**: just those cards. Or type the list (`0,1`, numbered from 0
  the way HIP and CUDA count them).

The command gets the variable the picked cards' runtime reads, so it shows what
really runs:

```
HIP_VISIBLE_DEVICES=0,1 llama-server --model ...
```

| decided by | gets |
| --- | --- |
| a remote launcher (`/app/bin/remote-llama rocm`) | that backend's variable: `HIP_VISIBLE_DEVICES`, `CUDA_VISIBLE_DEVICES` or `GGML_VK_VISIBLE_DEVICES` |
| the picked cards' names in the GPU telemetry | AMD / Instinct / Radeon -> `HIP_VISIBLE_DEVICES`, NVIDIA / GeForce / RTX -> `CUDA_VISIBLE_DEVICES` |
| cards the telemetry has not named: what this machine has | ROCm (`/dev/kfd`, `rocm-smi`) -> HIP, NVIDIA (`/dev/nvidiactl`, `nvidia-smi`) -> CUDA, nothing to go on -> both |

The field numbers every card of the machine, AMD cards first, as the Performance
page does. CUDA counts only NVIDIA cards, from 0. So an NVIDIA card picked as GPU 2
beside two AMD cards becomes `CUDA_VISIBLE_DEVICES=0`, and the Builder shows that
command as GPU 2 again. A variable you type by hand is used as typed.

The line under the field names the cards and the variable. Picking cards replaces
whatever pin the command had. Profiles saved with the earlier `ARGOS_GPUS=0,1`
open in the Builder with the real variable, and still launch right if never
reopened.

# Context from the VRAM card

The Builder's **VRAM** card has a table of the KV cache alone, by cache type and
context. Click a cell to use that context and that cache type (`-c`, `-ctk`,
`-ctv`); click a column heading to change only the context.

The table shows the main cache types (f16, q8_0, q5_0, q4_0, turbo3, plus the
one your command uses). **Show all** lists every type, including bf16,
f8_e4m3, q5_1, q4_1, iq4_nl and turbo2/4/5/6; **Main types** goes back. Once the default server
has been **Check**ed, a type its llama.cpp build has no fast FlashAttention kernel
for is marked with `·` (hover for why): it runs, but every generated token
converts the whole cache to f16 first. The **KV cache** field in Settings works
the same way: its list ends with **Show all**, which lists every K/V pair the
build compiled, mixed ones too (for example `q8_0 / turbo5`).

# Time to first token

Under VRAM the Builder has a **Time to first token** card for the same command.
It splits the wait into the **load** (cold start only: reading the file, GPU
upload, warmup) and the **prompt** (prompt tokens ÷ prompt speed, paid on every
request), with a warm and a cold row per prompt length.

Both numbers come from what Argos measured for this model: the load time of
earlier loads (this config first, then the same `-lm` load mode) and the median
prompt speed of its requests and benchmarks. Without measurements the load is
the file size ÷ the read speed plus a start overhead, set in **Settings → Time
to first token** (NVMe ~2–3 GB/s, SATA SSD 0.5, HDD array 0.2). Prompt speed
stays unknown until the model has run a request or a benchmark.

The card lists the model's other measured configs: click one to take its
settings. **Settings that change it** names the flags that move TTFT, each with
a **Try** button: `-lm dio-auto` instead of `dio` (a reload then comes from the
page cache in RAM; on llama.cpp builds without it, `-lm none`), `--no-warmup`, a larger `-ub`, `-fa on` and `--cache-reuse` (a
chat's next turn processes only the new part of the prompt).

# Stretching to 1M with RoPE

For a model trained on less than 1M tokens the table has a last column, **1M
RoPE**, and the card has a **RoPE (YaRN) to 1M context** switch. Turning it on
writes, for a model trained on 256K:

```
-c 1048576 --rope-scaling yarn --rope-scale 4 --yarn-orig-ctx 262144
```

The scale is 1M divided by the trained context. Turning it off removes the three
RoPE flags and sets the context back to the trained one. Clicking a context at or
under the trained one also removes them.

What goes wrong:

- The KV cache grows with the context: at 1M it is four times the 256K column.
  Check the total against your cards before saving.
- Quality drops at long range when a model is stretched past what it was trained
  on. Some models document their own YaRN settings; when they do, use those.
- Without the RoPE flags, a context past the trained one is flagged on the card:
  the model will not cope with it.
