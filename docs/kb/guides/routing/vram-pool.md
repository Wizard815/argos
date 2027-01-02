---
title: VRAM-aware pool router
summary: Put every model in one pool so models load side by side while VRAM fits, and only the cheapest idle model is evicted when it does not.
category: guides
tags: [routing, pool, vram, schedule rules, keep in use, hours, dip guard, parallel, tokens per second, eviction, swap, gpu, memory, persistent, slot cache, saved context, ctx]
config_keys: [routing, models.*.vram, routing.router.settings.pool.protectWaits, routing.router.settings.pool.protectWaitSeconds, routing.router.settings.pool.maxWaitSeconds, routing.router.settings.pool.answerFirst, routing.router.settings.pool.oneAtATime, routing.router.settings.pool.shareGuard, routing.router.settings.pool.busyGuard, routing.router.settings.pool.dipGuard, routing.router.settings.pool.cpuFallback, routing.router.settings.pool.rules, routing.router.settings.pool.timezone, savedContextsFile, slotSavePath]
updated: 2026-12-30
---

# VRAM-aware pool router

With the default `group` router every model is in one swapping group, so
loading any model unloads the others, even a 0.6B model next to a 30B one
with plenty of free VRAM. The `pool` router fixes that: models share the
GPUs while they fit.

```yaml
models:
  qwen-30b:
    cmd: llama-server --port ${PORT} -m /models/qwen3-30b-q4.gguf -c 32768
    vram: 26          # weights + KV cache for -c 32768
  qwen-0.6b:
    cmd: llama-server --port ${PORT} -m /models/qwen3-0.6b.gguf
  whisper:
    cmd: whisper-server --port ${PORT} -m /models/ggml-large-v3.bin
    vram: 4

routing:
  router:
    use: pool
    settings:
      pool:
        cards: [32, 32]   # empty = detect the cards at startup
        reserveGiB: 2
        protectSeconds: 600
        persistent: [whisper]
```

## How it decides

1. If the requested model fits next to everything running, nothing stops.
2. Otherwise running models are ranked: idle first, then models used in the
   last `protectSeconds`, busy models last. Within each, the model that is
   quickest to reload and idle longest goes first. Load times are measured.
3. Models are taken in that order until the new one fits. Any that turn out
   not to be needed are put back.
4. `persistent` models are never evicted for another model.
5. A model used in the last `protectSeconds` stays loaded (`protectWaits`,
   on by default): a request for another model that needs its room waits
   instead of unloading it. Without this, an agent such as Hermes lost its
   model between two prompts: the moment the model went idle, a queued
   request for another model unloaded it, and the next prompt reloaded it
   from scratch, prompt cache and all.

## Waiting requests: Hold, Go next, Cancel

A request that waits says why on Schedule -> Live: held, waiting for room
(the model it needs is busy), or waiting for a protected model. Each running
request has buttons:

- **Hold** keeps a waiting request from unloading anything until
  **Release**. A model already loaded with room still serves it.
- **Go next** sends it now, past a hold, the one-at-a-time line or a
  protected model (which then unloads).
- **Cancel** stops it: the client gets an error and the model stops working
  on it.

An app can ask for the same up front with `X-Argos-Priority: low` (like
Hold) or `high` (like Go next, only for a key with scheduler access
`control`); see the guide on apps that plan around the scheduler.

### Keep the prompt cache across a restart

A model restarted for new settings (a profile edit) loses every slot's cache,
and each chat then reads its whole conversation again: 100k tokens is minutes,
longer with two chats reading at once. Run the model with
`--slot-save-path /tmp` (Builder -> Context & chats -> **Keep cache**) and
Argos has llama-server save each slot to a file there before the restart, then
loads it back once the model is up, before its first request.

It is only loaded when nothing that shapes the cache changed: the model file,
context, cache types, RoPE, `--parallel` and KV unified. A sampling change
(temperature, top-k) keeps it; a RoPE change starts empty, because a cache
built with other RoPE settings loads without error and answers wrong. The path
is inside the llama.cpp container, and each file is as big as that slot's
cache (hundreds of MB at 100k tokens). In Mode 2 every load is a new container,
so mount a folder there for it.

### Save a chat's context by name

The same files can hold a chat for later: save its cache as `projectX` today,
load it back tomorrow, and its next turn starts where it stopped instead of
reading the whole conversation again. Hermes Studio's `ctx` tool and `/ctx`
command call these:

```text
GET    /api/ctx                list saved contexts, newest first, with fits
POST   /api/ctx/save           {"name": "projectX", "match": "first words of the chat"}
POST   /api/ctx/restore        {"name": "projectX"}
DELETE /api/ctx/projectX       forget the name
```

Instead of the flag in each model, `slotSavePath` adds it to every
llama-server model that has none (not to commands chained with `||`, `&&`,
`;` or `|`). With docker-llama, `/app/models` is mounted read-only: mount a
writable folder with `ARGOS_DOCKER_VOLUMES="/mnt/nvme/slot-cache:/slot-cache"`
and set `slotSavePath: /slot-cache`.

Hermes Studio saves long chats by itself when they go quiet (`min_tokens`: a
save is skipped below that size or when nothing changed) and loads them back
before the chat's next turn (`"if_needed": true`: skipped while a slot still
holds the chat).

Argos finds the slot by `match` (text from the chat's first message), else
`model` plus `slot`, else the conversation that ran last. On restore it loads
the file into a free slot and points that conversation at it, so its next
turn goes there. Keep the list across restarts with:

```yaml
savedContextsFile: /app/config.d/saved-contexts.json
models:
  coder:
    cmd: llama-server -m /app/models/coder.gguf --parallel 2 --slot-save-path /app/models/slot-cache
```

What goes wrong:

- llama-server will not start if the `--slot-save-path` folder does not exist
  inside its container: create it first. `/tmp` is lost when the container goes.
- A restore is refused when the model now runs with other cache settings
  (model file, context, cache types, RoPE, `--parallel`, KV unified), or the
  model isn't loaded: send it a message first.
- A busy slot is not saved or overwritten: try again when the answer is done.
- It only helps the same conversation. A new chat with another system prompt
  shares little of the cache.
- Deleting a name does not delete its file (llama-server can't); saving the
  name again overwrites it. Files are hundreds of MB at 100k tokens.
- Without `savedContextsFile` the names are lost when Argos restarts, though
  the files stay.

### Loop guard

A client stuck in a loop (an agent repeating the same tool call and getting the
same error back) sends the same request again and again: the same tokens in and
out every time, for as long as nobody notices. Schedule -> Live -> **Loop guard**
watches for it: 25 requests (Settings: `guard.repeats`) from one client to one
model that wrote the same size of answer (within 5%, at least `guard.tolerance`
tokens) and read about the same (within a quarter) is a loop. A prompt that
moves a little each turn (70-83 tokens in, 61 out every time) is still one, and
a few requests of another chat from the same client in between do not hide it.

Two apps on one machine share an address, so the guard also tells them apart by
their User-Agent (Requests shows it under the address): a stop covers one app on
one address for one model, and Hermes keeps running while Codex is stopped.
Another chat of that same app on that model is stopped too. "Only warn" leaves
it to you.

- **Stop** (the default): the engine refuses that client's requests to that
  model with HTTP 429 and the reason, and cancels the ones running. Most agents
  stop on the error. Other clients and other models are not touched.
  **Let it run** lifts it and does not flag the same loop again.
- **Only warn**: it shows on Live and in the event log, nothing is refused.

Embeddings are never counted (the same text embedded again is normal). An
engine restart lifts every stop.

With `protectWaits` on, a request for another model waits two ways:

- **The model is idle:** for `protectWaitSeconds` (15) after its last prompt,
  the gap a chat or agent leaves between prompts (a tool call, a human
  reading the answer). Then the other model loads.
- **The model keeps busy:** for `maxWaitSeconds` (60) at most. Then the
  protected model finishes the prompt it is on, its newer prompts queue
  behind the waiting request, and the other model loads; those prompts get
  the same 60 s back.

```yaml
        protectWaitSeconds: 15
        maxWaitSeconds: 60
```

What goes wrong: before these, the wait was the whole `protectSeconds`
(600): two profiles of one model that cannot share the GPUs waited up to ten
minutes for each other. `protectWaitSeconds: 0` and `maxWaitSeconds: 0` bring
that back. `protectWaits: false` lets protection only order evictions.

## Per-card placement

With per-card sizes (`cards`, or detection when `vramGiB` is 0) the pool also
chooses **which card** each model runs on, and sets `HIP_VISIBLE_DEVICES` when
the model starts:

- A model that fits on one card goes on one card. Of the cards with room it
  picks the one with the fewest models, then the most free VRAM, so the cards
  share the work and each model gets a whole card's compute and bandwidth.
- A model bigger than a card is split over the cards with the most room.
- Fragmentation counts: 22 GiB free in total is no use for a 28 GiB model when
  neither card has 28 free, so the pool evicts until one card does.
- A `HIP_VISIBLE_DEVICES` in a model's `env` limits the cards it may use. A
  pin to more than one card (`HIP_VISIBLE_DEVICES=0,1`) means use all of them.
- A `cmd` with `--split-mode tensor` or `row` (`-sm`) is spread the same way over
  every card it may use, since those modes exist to share each layer across
  GPUs. `layer` (llama-server's default) and `none` still fit on one card.
- How much room that needs depends on the mode, because llama.cpp picks the cut
  points differently: with no `--tensor-split`, `tensor` divides the model
  evenly, so every card it uses has to hold its exact share, while `layer` and
  `row` split in proportion to each card's free memory, so what has to cover the
  model is the cards' free space together.
- A model too big for one card is placed on the cards with the most room, and
  again together they have to cover it - not half each, which turns away a model
  they can hold as soon as one card is a little tighter than the other.
- Card ids come from `rocm-smi`, the numbering `HIP_VISIBLE_DEVICES` uses. If
  `rocm-smi` is missing the pool falls back to `/sys/class/drm`, numbers the
  cards that have VRAM 0, 1, ... in that order (HIP's usual order, whatever
  the DRM `cardN` numbers are) and warns. Set `cards` to be sure.
- Set `placement: off` to plan by total VRAM only.

Do not hard-code a card split such as `-ts 1,1` or `--device` in a model's
`cmd` when the pool may put it on one card; the pool decides the cards.

## Other apps on the GPUs

Every 5 seconds the pool reads how much VRAM each card really has in use
(the same reading as the Performance page: LACT, `rocm-smi` or `/sys/class/drm`) and takes away what its own running models
account for. The rest belongs to something Argos did not start: a game,
ComfyUI, a llama-server from another container. The pool plans around it, so a
model is not placed on a card that only looked empty. The first `reserveGiB`
(split over the cards) covers the driver and a desktop; only usage beyond it
takes room from models.

- The smallest of the last four readings counts, so a model still unloading is
  not taken for another app. New usage by another app counts within about 20
  seconds.
- `GET /api/pool` shows it per card as `other_gib`, with `live_used_gib` the
  card's own reading, and `free_gib` is what is left for Argos. Schedule -> Live
  draws it as a hatched **other apps** segment on the card.
- If an Argos model holds more than its `vram` says, the extra shows as other
  apps too. Raise that model's `vram` so the plan matches.

### Busy GPUs: busyGuard

VRAM is not the whole story. Another app can hold 200 MB and keep a card's
compute 100% busy, and a model placed there runs at a fraction of its speed.
So the pool also reads each card's compute use every 5 seconds (the
Performance page's reading, else `rocm-smi --showuse`, `nvidia-smi` or
`gpu_busy_percent` in sysfs; argos-node cards send theirs in the heartbeat).

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        busyGuard:
          enabled: true        # default: on
          minBusyPercent: 50   # default: 50
```

- Only readings taken while none of Argos's own models on the card is
  answering, loading or finished in the last 10 seconds count. Argos's own work
  never marks a card busy.
- The lowest of the last four of those readings is the card's "other work"
  number, so it has to stay busy for about 20 seconds. A spike does nothing.
- A card at or above `minBusyPercent` goes **last** when the pool picks cards
  for a new model: one card, a split over several, and "Any PC" placement
  (that PC's speed counts as cut by the busy share). It is not a wall: when no
  other card has room, the model still goes there. Nothing already running is
  moved or unloaded.
- `GET /api/pool` shows per card `busy_pct` (everything now), `other_busy_pct`
  and `busy: true`; Schedule -> Live shows a "busy with other work" pill. The
  Schedule -> Plan tab has the switch and the percent.
- No reading on the box (no LACT, `rocm-smi`, `nvidia-smi` or sysfs): no card
  is ever marked busy, and placement is by VRAM alone, as before.

### Several chats on one model: dipGuard

VRAM says a model started with `--parallel 4` has room for four chats. It
says nothing about speed: the four share the GPU's compute, so each answers
slower than one alone. On some models a second chat costs each 10%; on others
four chats each get a quarter of the speed. The dip guard compares speeds
instead.

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        dipGuard:
          enabled: true        # default: on
          maxDipPercent: 50    # each chat keeps at least half its speed alone
          minChats: 1          # this many always run together
          maxWaitSeconds: 60   # then a held chat goes anyway
```

- Each slot writes its own answer speed (`tg_3s`) to the log, so Argos sees
  every chat's speed separately. The model's speed alone is learned the same
  way the share guard learns it (one chat, nothing else busy on its cards).
- It also learns, per model, how fast each chat answered with 2, 3, 4 chats at
  once (only while nothing else on its cards was busy and no chat was reading
  a prompt). `GET /api/pool` lists it per model as `crowds`; Schedule -> Live
  shows it in "Chats at once".
- A new chat for the model waits while the chats it has answer under
  `100 - maxDipPercent` % of the speed alone now, or while it was seen with one
  more chat at once to drop under that. It goes when a chat finishes and the
  speeds are back, after `maxWaitSeconds`, or with Go next. Waiting chats go in
  arrival order.
- Lower `maxDipPercent` to keep each chat fast (fewer at once); raise it to
  let more run together for more tokens in total. The Plan tab has the switch
  and all three numbers.
- It covers models with `--parallel 2` or more, not `oneAtATime` ones. Until
  the speed alone is known nothing is held. Counted chats are the requests
  Argos let in, so it holds the right number even before the log shows them.
- It does not see GPU compute use: that is the busy guard, which only steers
  where a new model loads.

## Model sizes

Set `models.*.vram` in GiB, including the KV cache for your context size.
Or put the sizes in the pool block, which lets a separate file in
`-config-dir` supply them without redefining any model:

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        cards: [32, 32]
        sizes: {qwen3-30b: 22.5, whisper: 4}
```

`models.*.vram` wins over `pool.sizes`, and either wins over the estimate.
Without it the size is estimated from the `-m` file (weights + 20% + 1 GiB;
split GGUFs are summed). A model with no `vram` and no `-m` file has an
unknown size and runs alone, like the group default. The log warns about each
one at startup.

## Watching it: GET /api/pool

`GET /api/pool` reports what the pool is doing right now: each card's planned
use and the models on it, every model's state, size and card, the requests
queued (with how long each has waited) and the models loading. With any other
router it answers `{"enabled": false}`. Model sizes there are the pool's plan;
each card's `live_used_gib` and `other_gib` are read live (see Other apps on the
GPUs).

The builder's **Schedule -> Live** shows this next to a **Requests** feed: the
engine's newest requests (chat, embeddings, benchmarks, audio), who sent them,
the context in and out, speeds and status, and how many each model is working
on now. **Usage -> GPU** has the same feed under its charts with **Recent
requests** ticked. Only requests through the engine appear; a client talking to
a llama-server port directly bypasses it.

Each model also reports what its llama-server slots are doing
(`models[].slots`), read from its log: a slot reading a prompt (prefill, with
tokens done of total and speed) or generating the answer (tokens out, speed
now). A model run with `-np 2` serves two chats at once, so it can show one
slot generating while the other reads a new prompt. Live lists every busy slot
under **Working now** and gives each running request its slot's status; a
request with no free slot shows **waiting**, and a busy slot no request through
Argos accounts for shows **not through Argos**.

A model that exits without being asked to (a crash, or a failed start) is
reported in `models[].crash` with the first fatal line it printed
(`GGML_ASSERT`, a segfault, out of memory, a GPU error). After three crashes in
ten minutes, requests for it get a 503 naming that line instead of starting it
again; **Load** from Schedule -> Live (`POST /api/crashes/clear/<model>` on the
engine) lets it start again. `GET /api/inflight` lists every
request still running, and the same state is on MCP as `schedule__pool_status`,
`schedule__requests_in_flight` and `schedule__recent_requests`.

## Small helpers on the CPU: cpuFallback

A model listed in `cpuFallback` that does not fit on the GPUs beside what is
loaded is started on the CPU instead of unloading anything: with every GPU
hidden (`HIP_VISIBLE_DEVICES=-1`, `CUDA_VISIBLE_DEVICES=-1`), so llama.cpp finds
none and runs it on the CPU whatever its `-ngl`. It holds no VRAM there and
never causes an eviction; Live marks it **on CPU**. Its next load goes back to
the GPUs if they have room then.

```yaml
        cpuFallback: ["qwen3-0.6b", "nomic-embed-text-v2-q8"]
```

The builder fills it with the assistant's models whose **When the GPUs are
full** is "Run this model on the CPU instead" (Settings -> Assistant: one
choice each for the chat, escalation and embedding models; the others are
"Wait for the GPUs" and "Switch to a CPU model"). Before that choice existed,
the chat and embedding models ran on the CPU by default, and those settings
still default to that. What goes wrong: a llama.cpp build with
GPU-only features in the command (a KV cache type with no CPU kernels, `-sm
tensor`) can fail on the CPU; give such a model a plain command.

## Two chats on one model: answer first

A model run with `-np 2` (or more) serves several chats at once, and
llama.cpp builds each GPU batch from all of them: one token for a chat that is
answering, up to a whole batch of a chat reading its prompt. While one chat
reads a long prompt, the other's answer drops from tens of tokens a second to
one or two, until the prompt is read. Neither chat is held; they share the GPU,
and the answer gets the small share.

Argos cannot split one batch differently or pause a slot inside llama-server,
but it can choose when a request goes in. With **answer first**, a long new
prompt waits while another chat on that model is answering, then goes as soon
as the answer ends (an agent's turns leave a gap at every tool call). Live
shows it as **held**.

It is **on by default for every model with `--parallel` 2 or more** (`auto`),
and it decides by time, not size: once Argos has seen the model read a few
prompts (from its log), a new part waits only when reading it would slow the
answering chats for more than `stallSeconds` (3). Before the speed is known,
`minPromptTokens` decides. A model auto added waits `autoMaxWaitSeconds` (20)
at most, a listed one `maxWaitSeconds` (300). `auto: false` keeps it to the
models listed.

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        answerFirst:
          models: ["qwen-coder--2chat"]
          stallSeconds: 3         # wait only if reading it slows answers longer
          minPromptTokens: 4000   # before the speed is known
          maxWaitSeconds: 300     # the longest a listed model's prompt waits
          autoMaxWaitSeconds: 20  # the same for every other --parallel model
```

### Each conversation back to its own slot, and its own copy

llama-server keeps each slot's prompt in its cache, so a chat's next turn
reads only its new part, but only in the slot that read the earlier turns.
Argos recognizes a conversation by its start (the system prompt and the first
user message) and sends every turn to the same slot (`id_slot`) while that
slot is free; a busy slot is never asked for, so a turn never waits behind
another chat when another slot is free. A model run as one copy per GPU (GPU
mode: one per GPU) sends a conversation back to the copy that has it, while
that copy has room. A client that sets `id_slot` itself is left alone.

### Apps take turns in the line

Requests over a model's `concurrencyLimit` wait in line. When a slot frees,
it goes to the app with the fewest requests running on that model (by API
key, else address); between equals, the one served longest ago. One agent's
burst of twenty requests cannot keep Hermes waiting behind all of them.

### Seeing it

Schedule -> Live -> **Chats right now** shows every busy slot: reading a
prompt (how far, how fast) or writing an answer (tokens a second), and warns
when a prompt is slowing the answers or the answers are uneven. Profiles ->
**Tips** says when a profile would do better as one copy per card, with
another split mode, or with a smaller `-ub` (a prompt is read in chunks of
`-ub` tokens and every answer waits for each chunk).

Two answers at once can be slow too: on some builds two chats generating
together run at a quarter of the speed each. **One at a time** (Plan, or Live
-> ⋯) lets one request into the model and queues the rest in Argos, in order,
so each runs at the speed it has alone. With `-np 2` that still pays: each
conversation keeps its own slot's cache, so switching chats does not re-read
the prompt. It replaces answer first for that model.

```yaml
        oneAtATime: ["qwen-coder--2chat"]
```

A waiting request shows **held** on Live with its place in line; **Go next**
sends it first (to the front of the line, or past an answer-first hold).

## Two models on one GPU: share guard

Two different models are not held for each other by default: each gets its
own requests. On a card they share, the GPU takes turns between the two
processes, so one model's work slows the other's answer there, and a model
split across both cards is as slow as its slowest card.

How much depends on the pair, so Argos learns it from the logs: each model's
answer speed (its slots' `tg_3s`) when nothing else on its cards is busy, and
its speed while a given other model is busy. Live -> **Sharing a GPU** shows
it ("40 t/s alone, 8 t/s beside the 10 GB model: −80%"). With the **share
guard** on (Plan), a new request for a model waits while another model on the
same GPU is answering, if that one was seen to slow down more than
`maxSlowdownPercent` beside it; it goes when the answer ends, after
`maxWaitSeconds`, or on **Go next**.

```yaml
        shareGuard:
          enabled: true
          maxSlowdownPercent: 50
          maxWaitSeconds: 120
```

It learns by watching, so the first time two models overlap nothing is held;
after three readings of a pair it acts on them. A model answering two chats of
its own is not sampled (it slows itself), and models on different cards never
hold each other.

The size is the prompt's *new* part, estimated at four bytes a token: the next
turn of a conversation the model already has cached counts only its new
messages, so it is not held. What goes wrong:

- **A chat waits a long time:** the other chat writes a long answer. Lower
  `maxWaitSeconds`, or turn answer first off for that model.
- **A short turn is held anyway:** it came from a conversation Argos has not
  seen in its last 16 requests to the model, so all of it counted as new.
- **It never holds:** it reads which chat is answering from the model's log;
  a llama-server that does not log its slots (`print_timing` lines) is never
  seen answering.

## What goes wrong

- **Out of memory on load:** a `vram` value is too low, or the estimate missed
  a large context. Raise `vram` or `reserveGiB`.
- **Models still swap out:** check the startup log for "unknown VRAM size",
  and for "could not detect VRAM" (set `cards` or `vramGiB`).
- **A model lands on the wrong card:** the log shows "gpu placement: binding
  ..." for every start. Check the ids against `rocm-smi`.
- **A model went to the GPU another app is using:** no other card had room,
  or the app had been busy for less than about 20 seconds, or under
  `minBusyPercent`. Check `other_busy_pct` in `GET /api/pool`.
- **A model unloads after a few minutes:** that is its `ttl`, not the pool.
  See `guides/model-runtime/ttl-and-unloading`.

## Auto hold

`pool.autoHold.enabled: true` (Schedule -> Plan -> **Auto hold**, off by
default) lets the pool decide from use.

- **Busy:** `hotRequests` (5) requests in the last `hotMinutes` (10). Low
  priority requests do not count. A busy model is treated like one a rule
  keeps: other work loads on another GPU with room, else waits.
- **Quiet:** unloaded when another request needs its room, once it was idle
  `idleSeconds` (60) or twice its measured load time, whichever is longer (at
  most 5 minutes). Its chats are saved first when it has `--slot-save-path`.
  This replaces `protectWaitSeconds`.
- **Turned away:** a request that has waited `giveUpSeconds` (300) for a busy
  or kept model, or for a rule's hours, gets a 429 `busy, try later`. Go next
  and low priority holds are not affected.

A model that is called every couple of minutes stays busy for as long as that
goes on, so other work for its GPU is turned away until it stops.

## Schedule rules

A rule picks requests and says how they are scheduled. It matches a request
when the model is in `models` and the app (API key name or `X-Argos-App`) is
in `apps`. An empty list matches any; one of the two must be set.

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        timezone: America/Detroit   # for from/to
        rules:
          - name: long sessions
            models: [writer-70b]
            keepMinutes: 30
            saveContext: true
          - name: overnight jobs
            apps: [indexer]
            from: "23:00"
            to: "07:00"
            lowPriorityOnly: true
```

**keepMinutes: stay on the GPU while in use.**

- A model that served a matching request is not unloaded, until that long after
  the last one, for a request no `keepMinutes` rule covers. The pool first
  tries every machine in that request's model's list; when none has room it
  waits. `maxWaitSeconds` does not apply.
- Schedule -> Live -> **Go next** overrides it. `X-Argos-Priority: high` does
  not.
- Requests a keep rule covers can still unload each other's models.
- A `failover` selector passes over a target that a rule would make wait.
- Unload by hand, a `ttl` and the schedule's idle unload after that time still
  work.

**saveContext: save chats around a swap.** Before the model is swapped out,
each used slot is saved; it is loaded back before the model's first request
next time. It needs `--slot-save-path DIR` in the model's command, with a folder
that exists where llama-server runs. When Argos sees the same folder, it deletes
each file after loading it; on another PC the file stays and the next save
writes over it. A failed save or load is logged and the swap goes ahead.
Restarting Argos forgets a waiting save.

**from / to: hours.** Outside them, a matching request that would have to load a
model waits until `from`. A model already loaded answers at any hour. With
`lowPriorityOnly`, only requests sent with `X-Argos-Priority: low` are held.
The client may give up long before then and has to retry. Without `timezone`
the hours are in Argos's clock, which is UTC in most containers.

**What waiting costs.** A waiting request keeps a web server thread busy, so at
most 8 requests wait for a rule at once. More get a 429 that says why. Through
Argos's port a request also gets a 503 (`wait_timeout`) after 10 minutes without
an answer. So a job held for night hours has to be retried: Argos does not keep
it until the hours open.

The Schedule page's Plan tab edits these under **Schedule rules**.
