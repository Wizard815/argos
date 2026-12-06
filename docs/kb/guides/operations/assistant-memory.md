---
title: The Assistant and its memory
summary: How the built-in Assistant picks its small or bigger model, what its memory holds, when records are embedded, and what happens when you switch the embedding model.
category: guides
tags: [assistant, memory, embeddings, embedding model, escalate, small model, rag, search, checklist, builder]
config_keys: []
updated: 2026-12-06
---

# The Assistant and its memory

The Assistant answers questions about this machine: GPUs, speeds, profiles,
past crashes, the command in the Builder, a failed checklist run.

## Small model, bigger model

- The **chat model** (Settings → Assistant) is small. It reads off the live
  data, the Builder's VRAM estimate and the few memory records found by words
  and links (notes, past events). It never loads the embedding model.
- A question about the past, advice, comparisons, or "will this fit / make it
  fit" goes to the **bigger model** (Hard questions), which also searches the
  memory by meaning. The small model can hand a question over with `ESCALATE`,
  and an answer with numbers Argos never gave it is asked again of the bigger
  model.
- The bigger model is, in order: the escalation model if loaded, the biggest
  idle model already loaded, or the escalation model loaded fresh if it fits.
- "Ask the assistant" on a checklist run, and questions about log lines, go to
  the bigger model when one can answer now.

What goes wrong: with no bigger model set and none loaded, hard questions get
the small model's answer with a warning, or "no bigger model can answer now".

## What the memory holds

Plain text, one record per row: events (all of them), notes, profiles, speed
benchmarks, checklist runs (score and what failed), loads, per-model speeds
and configs, new settings, and Odysseus' Brain when connected. Read it under
Assistant → Memory: **Search** finds records like the Assistant does,
**Browse** lists them newest first by kind, with which embedding models have
a vector of each. `GET /api/assistant/memory/records?source=&q=&before=` is
the same list as JSON.

## When records are embedded

In batches (`memory.batch`, 16 texts a request), never one by one:

- **auto**: a CPU embedder embeds in bursts when no model has had a request
  for a minute; a GPU embedder only embeds what a search needs (32 records a
  search).
- **quiet**: bursts in downtime on any embedder; a search embeds only its
  question.
- **search**: only when a search needs them.

Update now embeds up to 512 at once in the background of the page; it no
longer holds up the 15-second tick while it runs.

## Switching the embedding model

Vectors are kept per embedding model (`memory_vectors`). Switch to another
model and it embeds the records for itself; switch back and nothing is
embedded again. Memory → Free deletes another model's vectors to get the
space back. Re-embed everything clears only the model in use.

What goes wrong: two profiles of one model (GPU and CPU) share vectors; two
different models never do, so the first switch to a new model has a backlog.
