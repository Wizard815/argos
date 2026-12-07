---
title: Checklist benchmarks (graded quality tests)
summary: Run prompt checklists (Argos YAML or Inspect AI tasks) against a model, graded pass or fail with reasons, tied to the launch command, with the Assistant explaining failures.
category: guides
tags: [benchmark, checklist, eval, evaluation, quality, grading, rubric, judge, inspect, inspect ai, temperature, kv cache, moe, tool calling, long context]
config_keys: []
updated: 2026-12-06
---

# Checklist benchmarks

Speed tests tell you how fast a model is. A checklist tells you whether it
still gets things right with these settings. Use it after you change a
quant, the KV cache type, MoE offload, the context size or the temperature.

Open **Playground -> Checklists**, pick a checklist and a model, and press
**Run checklist**. Every item comes back **pass** or **fail** with the reason
("missing “391”", "cut off at max_tokens (64)", "repeats itself"). Each run
keeps the model's launch command, its profile and the sampling used, so
**Earlier runs** compares the same checklist across settings.

The model picker shows what Argos knows about the model: VRAM it took and
its speeds (from Inventory, once it has been loaded), plus quant, context,
KV cache, GPU layers and MoE offload from its launch command. Temperature is
a slider; tick **use the checklist's** to keep the checklist's own.

**Recent tests** lists every run. **Details** opens one: the setup, then each
answer (failures first) with its prompt, thinking, answer, tool calls and
every check. Thinking is kept for each answer (the first 12,000 characters).

**Ask the assistant** works on the whole test or on one answer. It gets the
failures (or that answer with its thinking), the launch command, the
sampling and the model's Inventory record, and says whether the model or the
settings are at fault and what to change.

**Export**: the download icon on a checklist saves its file; a test exports
as JSON (everything, log included) or CSV (one row per answer).

## Built-in checklists

| Checklist | What it catches |
|---|---|
| Basics | broken quants, bad cache, ignoring the format |
| Long context recall | facts lost in long prompts: compare `-ctk`/`-ctv` types and `-c` sizes. Items that need more context than the model was launched with fail. |
| Tool calling | wrong tool or arguments: often a chat template or missing `--jinja` |
| Sampling stability | loops, rambling and cut-offs: run it with **Repeats** at two or three temperatures |

## Write your own (YAML)

Import a `.yaml` file or paste one:

```yaml
name: House questions
description: what FAITH gets asked most
system: You are a helpful home assistant.   # optional
settings: {temperature: 0.2, max_tokens: 512}   # optional; the Run form can override
items:
  - id: math
    prompt: What is 17*23? Just the number.
    checks: [{contains: "391"}, {max_words: 3}]
  - id: recall
    haystack: {words: 6000, needle: "The vault code is 4417.", at: 0.4}
    prompt: What is the vault code?
    checks: [{contains: "4417"}]
  - id: lights
    prompt: Turn on the kitchen lights.
    tools: [{type: function, function: {name: light_on, parameters: {type: object, properties: {room: {type: string}}}}}]
    checks: [{tool_call: {name: light_on, args: {room: kitchen}}}]
  - id: tone
    prompt: Explain DNS to a ten-year-old.
    rubric: Simple words, correct, under 80 words.
```

Checks: `contains`, `not_contains`, `contains_any`, `contains_all`, `equals`,
`regex`, `not_regex`, `max_words`, `min_words`, `max_chars`, `json` (with
optional `keys`), `tool_call` (`name`, optional `args`) and `no_loops`. A
`file` item (below) is graded by its file instead.
Text checks ignore case. `<think>` blocks are taken out of the answer before
checking. An answer cut off at `max_tokens` always fails, with that reason.

A `rubric` is graded by a judge model, picked as **Judge**:

- **the model being tested** (default): nothing else has to fit in VRAM, but
  a model tends to pass its own mistakes.
- **grade later**: rubric items wait. When the test is done (and the tested
  model unloaded, if the judge needs its VRAM), press **Grade** on the test
  and pick any judge. Grade can also re-grade a test with a different judge.
- **the Assistant's model**, or any other engine model: fairer, but it loads
  next to the tested model.

A judge that cannot answer leaves the item **not graded** instead of failing
it. Every item needs checks, a rubric, or both. Most checks are exact rules
that need no judge at all.

**Temperature** and **top_p** are sliders; tick **use the checklist's** to
keep the checklist's own. **Max tokens** shows the checklist's value: it is
the longest one answer may be, thinking included.

## Files the model writes

An item with a `file` takes the code block from the answer as that file
(the block in the file's language, else the first one, else the whole
answer). Then:

- `expected`: the file is compared line by line. Details shows the code with
  line numbers and a diff with the first line that differs.
- `run`: the command that runs it, with optional `stdin` and `exit_code`
  (default 0). It runs only when **Run the files the model writes** is ticked
  on the Run form: in an empty folder inside the Argos container, with no
  Argos secrets, a 20 s limit, 1 GiB of memory and no network where the
  container allows user namespaces (Details says when it could not cut the
  network). Off, those checks say **not run**.
- `expected_output`: what it printed, compared line by line.

```yaml
  - id: fizzbuzz
    prompt: Write fizzbuzz.py for 1 to 15. Only the code in one block.
    file:
      name: fizzbuzz.py
      run: python3 fizzbuzz.py
      expected_output: |
        1
        2
        Fizz
```

Trailing spaces and blank lines at the end do not count as differences. The
built-in **Code and files** checklist has Python, bash, stdin and exact-file
examples. Only `python3`, `bash` and the image's own tools are there to run
code with.

## Inspect AI tasks (.py)

Import an [Inspect AI](https://inspect.aisi.org.uk) task file to run it
against an Argos model. Argos runs `inspect eval` with the
`openai-api/argos/<model>` provider (plain chat completions) and reads the
log back: each sample is an item and each scorer a check. **Grader** sets the
model for model-graded scorers. **Limit samples** runs the first N.

- The Argos image ships with Inspect AI. An image built with
  `--build-arg ARGOS_INSPECT=0` does not have it: .py tasks then refuse to run.
- A .py file is code and runs inside the Argos container. Only import files
  you trust.
- Datasets that a task downloads need the container to reach the internet.

## Where things are kept

Imported checklists and runs are files under `checklists/` next to the runs
folder (`/data/checklists` in the image). Set `ARGOS_CHECKLISTS_DIR` to put
them elsewhere. The newest 200 runs are kept.

## What goes wrong

- **Every item fails with "the request failed"**: the model did not load, or
  the engine is down. Check the model under Playground first.
- **"a checklist is already running"**: one run at a time, so two runs don't
  slow each other's answers. Stop it, or wait.
- **Long-context items fail but short ones pass**: the launch `-c` is too
  small, or the KV cache type is too lossy. Compare with `-ctk q8_0`.
- **Rubric items say "not graded"**: the Assistant is not set up. Set it up
  under Assistant, or pick an engine model as Judge.
