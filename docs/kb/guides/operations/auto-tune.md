---
title: Auto-tune (let Argos find a model's best settings)
summary: Pick a model and say what you want from it; Argos launches it many ways, tests each, kills runs that crash or loop, and saves the best as named profiles.
category: guides
tags: [auto-tune, autotune, tune, tuning, benchmark, profile, kv cache, context, ubatch, batch, mtp, ngram, n-gram, moe, cpu-moe, n-cpu-moe, tensor split, env, environment variable, flags, vision, gpu, split mode, watcher, loop, ttft, assistant]
config_keys: []
updated: 2026-12-26
---

# Auto-tune

Open **Playground -> Auto-tune**. Only the model is needed; everything else
is optional.

- **Model and quants.** Pick the model, then one or more of its quants. Each
  picked quant is one more setting the search tries.
- **What do you want from it?** Plain words. The assistant reads them to plan
  the tune. With no bubbles picked, the words pick them.
- **Bubbles.** Coding, Creative writing, Chat, Tools / agents, Long documents,
  Reasoning. Click once for yes, twice for **more**. They decide what counts:
  coding and long documents value reading speed and context, creative and
  reasoning value writing speed, chat and agents a quick first token.
- **Vision, MTP drafting, GPUs.** Vision needs an mmproj file beside the
  model, MTP an MTP head. MTP is Off, On, or **Try both** (it also tries a
  run with MTP off, for when MTP makes a model slower). GPUs: let it try one
  card and two, or force one or two.
- **Try n-gram drafting.** Tries `--spec-type ngram-simple` and `ngram-mod`
  as the drafter: no draft model and no VRAM. It helps answers that repeat
  their input (code edits). The speed prompt repeats a lot, so n-gram can look
  better there than in real chats; add a checklist to be sure.
- **Try MoE experts on the CPU.** For MoE models only. Tries 0, 25, 50, 75
  and 100% of the expert layers in system RAM (`--n-cpu-moe`, `--cpu-moe`).
  If the model doesn't fit the cards, the search starts with as many experts
  on the CPU as it needs to fit.
- **Also try (on and off).** Environment variables (`HSA_ENABLE_SDMA=0`) or
  flags (`--no-mmap`, `--mlock`). Each one is tried on and off like any other
  setting. Click a suggested chip or type your own. Anything that isn't a
  plain `NAME=value` or `--flag [value]` is dropped, and so are `-m`,
  `--port` and `--host`.
- **Targets.** Writing speed to aim for (past it, more speed counts only a
  little), reading speed at least, first token within, KV cache at most
  (caps the context), context at least.

## The three stages

1. **Default**: the model as Settings -> Prefab launches it, once. Every
   later run is compared with it.
2. **Search** (5-100 runs): each run changes one setting of the best so far
   (quant, GPUs, split mode layer/row/tensor, MoE experts on the CPU, KV
   cache type, context, ubatch, batch, flash attention, parallel chats,
   drafting, and your extras) and keeps it if it helps. Tensor split needs a
   llama.cpp build that has it; on other builds that run just fails. Then
   the assistant suggests up to three configs, then pairs of the best changes.
3. **Final** (1-10 configs): the best configs again, plus the fastest writer
   and the longest context. Three answers, three speed tests, and a prompt half
   the context long. A config **passes all** only if every test works.

Then it saves up to three profiles (best, fastest, longest context), named by
the assistant from what you asked for ("Qwen3-14B Q6_K coding long"), or by
the rules without it. With two or more quants picked, each quant is its own
model: the final stage tests the best config of each, and each gets its own
profile with its quant in the name ("Coder Q4_K_M", "Coder Q6_K"). Any run that worked can be saved by hand from its
details.

## MoE models with many experts

A MoE model with 128 or more experts per layer reads prompts slowly at the
default `-ub 512`: each expert gets only a few tokens at a time. Argos reads
the number of experts from the model file, and for these models the tune:

- tries `-ub` 512, 1024, 2048 and 4096 (other models: 256 to 2048), before the
  KV cache and context, with `-b` raised to at least the same number;
- uses a speed test of about 8,000 tokens in every run, when the context has
  room for it. A short prompt never fills a large micro-batch, so it can't
  show the gain.

You don't have to turn on **Try MoE experts on the CPU** for this. A larger
`-ub` needs more VRAM, which the fit check does not count: a value too big for
the cards runs out of memory, is killed, and the search goes on. It also makes
other chats wait longer while a prompt is read, so for a model that serves
several chats at once, compare with a run at 512 or 1024 before you save.

## Live board

The top of the Auto-tune tab is the tune's live board, laid out like the
labs L.A.B (Live Argos Board). While a tune runs it shows the GPUs (VRAM, temperature,
power, busy; the cards the run uses are marked), the stages with a square
per run, what the run is doing now (the model's log while it loads, the
answer as it streams with its speed, each speed test and checklist), a
killed run and why for 30 s, the best run so far against the default, and
the newest runs. Click a square or a run for its details.

## What the assistant remembers

Every finished tune goes into the assistant's memory: one record for the
tune (what you asked for, the default, the best, each change's score, what
was killed and why, the profiles) and one per run. They are embedded like
checklist runs, so "what's the best ubatch for Qwen3-14B on two cards" or
"why did the q4_0 cache fail" finds them. The speed tests are also in
Benchmarks and the checklist runs in Checklists, which the memory already
holds.

## Tests

- **Simple**: speed. Prompt reading and writing speed (the Playground's
  benchmark, also saved to Benchmarks -> Speed) and time to first token.
- **Advanced**: the checklists you pick, graded by the model under test, so no
  second model needs room on the GPUs.

Pick either or both for the search. The final stage uses the same tests, or
untick **Same tests as the search** to give it its own.

## The watcher

A run counts only when the model loads, answers in time and does not loop.
Everything else is killed, written down with the reason and the log, and the
next config is tried:

- the server exits, prints out of memory or a GPU error, or its log stops
  moving while it loads (240 s), or it is not ready in time (2 min + 12 s per
  GiB of model);
- no first token within the limit (60 s, or three times your first-token
  target), nothing written, or the answer repeats itself;
- a speed test or checklist runs past its time, the server dies during it, or
  a speed comes back 25 times the default's.

A setting that fails twice is not tried again. Six failures in a row stop the
tune: the starting setup itself is broken. Fix the profile or the Prefab and
start again.

## What goes wrong

- **Other models in the way.** Each launch first asks the engine to unload
  its models (untick **Free the GPUs** to keep them). An app that asks for a
  model during a tune loads it again; the next launch may then run out of
  memory and fail.
- **No GPUs seen.** Without GPU readings the tune cannot check that a config
  fits, so configs that are too big are launched and fail instead of being
  skipped.
- **Big models take long.** Every run loads the model. 20 search runs of a
  60 GB model can take hours; set **Stop after** to cap it. When time is up it
  goes straight to the final tests with what it found.
- **Small assistant models plan badly.** Everything the assistant suggests is
  checked in code, and the bubbles keep half the say in the weights.

From the Assistant chat, ask "tune Qwen3-14B for coding": it answers with an
**Auto-tune** button that fills the form in. Tunes are kept in `/data/autotune`
(`ARGOS_AUTOTUNE_DIR`), the newest 50.
