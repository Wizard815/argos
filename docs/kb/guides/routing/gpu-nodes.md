---
title: GPU nodes - use another PC's GPUs from one Argos
summary: Run argos-node on a second PC and the pool plans with its GPUs too, placing each model on the first machine in its list where it fits.
category: guides
tags: [nodes, multi-machine, gpu, remote, placement, pool, mi50, cluster, argos-node]
config_keys: [routing.router.settings.pool.nodes, routing.router.settings.pool.nodes.default, routing.router.settings.pool.nodes.models, routing.router.settings.pool.nodes.prefsFile]
updated: 2026-12-10
---

# GPU nodes

One Argos can use the GPUs of other PCs. Each other PC runs **argos-node**
next to its own llama.cpp. The main Argos keeps the one `/v1` endpoint your
apps use; it decides where each model runs and forwards to it.

Without nodes, a llama.cpp container on another PC (a Server over SSH) only
changes where `llama-server` starts. The pool still plans with this
machine's cards, so the other PC's VRAM is never counted.

## Two ways to use another PC

The Cluster page switches between them. One is on at a time: they would
compete for the same GPUs.

- **One pool** (this guide): the other PC runs argos-node. Argos picks the
  PC for each profile, and apps see one name.
- **Peers:** the other PC runs its own full Argos. Add it on the Cluster
  page with a name, its `/v1` URL and its API key. Every model it lists
  shows here as `<name>/<model>`, e.g. `codebox/fast`, and apps pick the
  PC by picking the name. Switching to peers switches the GPU nodes off
  (their models unload); switching back turns on only the ones it
  switched off.
  The peer's list is read every minute in the background. A peer that is
  down keeps its last list, and calls to it fail with its error.

## How it works

- Every 5 seconds the node posts its GPUs (total and used VRAM) and the
  `.gguf` files in its models folder to `/api/nodes/heartbeat`.
- The pool adds its cards as `<node>:<id>`, e.g. `pc2:0`, and reads their
  live use the same way it reads this machine's (other apps included).
- A model may run on the machines in its list, in order. It goes to the
  first one where it fits. A model that does not fit on this machine goes
  to the node instead of unloading something here, if the node is in its
  list. A model is never split across machines; to split one across PCs,
  use [RPC workers](rpc-workers.md).
- A node is only used for a model when it has the model's file (found by
  file name, so the folders can differ) and it is online.
- When the pool picks a node, Argos starts `argos-node run` in place of the
  model's command. The node runs its own `llama-server` with the same flags,
  on its own `127.0.0.1` only and on a port of its own (so a llama.cpp or
  another Argos already on that PC can keep its ports), and Argos forwards
  requests to it. Logs,
  slots and prompt progress show as for a local model. Unloading the model
  stops it on the node.

## Set it up

1. On the main Argos, put a long random string in `.env` and restart:

   ```sh
   ARGOS_NODE_TOKEN=3f9c...   # openssl rand -hex 32
   ```

2. On the second PC, from a copy of this repository:

   ```sh
   cp docker/node/.env.example docker/node/.env   # fill in ARGOS_URL, the same token, ARGOS_NODE_ADVERTISE
   docker compose -f docker/node/compose.yaml --env-file docker/node/.env up -d --build
   docker exec argos-node argos-node check          # GPUs, model files, and "Argos accepted this node"
   ```

   Build it on the llama.cpp image that already works on that PC
   (`BASE_IMAGE`/`BASE_TAG`; for MI50s your gfx906 build).

3. Tell Argos which models may use it, in the pool block:

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        nodes:
          default: ["local"]          # everything else stays on this machine
          models:
            qwen3-8b: ["pc2", "local"]       # the small box first
            embed: ["local", "*"]            # here first, then any node
          prefsFile: /app/config.d/nodes.json
```

Or pick it per model on **Cluster**. A pick there wins over the
config and is saved in `prefsFile`. It applies on the model's next load;
unload it to move it now.

A setup with two 32 GB MI50s here and one 16 GB MI50 on `pc2`: keep the big
models on `local`, and give the small and medium ones `["local", "pc2"]` so
they spill over instead of unloading what is loaded here.

## Models that are only on the other PC

Models → Library lists the node's `.gguf` files too. A model whose file is
only on the node is marked **on pc2**; one both PCs have is marked
**also on pc2**. Offline and switched-off nodes add nothing.

A model that is only on the node gets profiles like any other. It always
runs on a node that has its file, even when its list says `local`: this
machine has no file to open. If no connected node has it, the start fails
with llama-server's "file not found".

## Pick the PC in the profile

The Builder shows **Runs on** under the preset name once a node is
connected. It sets the same pick as Cluster, for that one
profile. Only nodes that have the model's file are offered. Save the
preset first; the pick applies on its next load.

## Let Argos pick the PC (Any PC)

Pick **Any PC: Argos picks the best one** in a profile's **Runs on**, or on
the Cluster page for one profile. To make it the rule for every profile with
no pick of its own, set **Default for profiles** on the Cluster page (saved
in the prefs file as `"default": ["auto"]`; in a config list the word is
`auto`).

Each time the profile loads, Argos looks at every PC that has its file and
room for it, and picks:

1. the one where it writes fastest, measured from its real answers there
   (16 tokens or more), divided by the requests that PC is already answering;
2. within 10% of each other: the PC running fewer models;
3. then the PC with the most free VRAM.

A PC the profile never ran on counts as the middle of the others, so it gets
tried. Speeds show in the Cluster table's **Speed** column. What goes wrong:
speeds live in memory, so a restart learns them again; a loaded model stays
where it is until it unloads, so a faster PC freeing up does not move it; and
it never evicts a model on one PC while another PC has room.

## Run one profile on several PCs at once

Pick **All at once** in a profile's Runs on (or on the Cluster page). Argos
starts a copy on each PC that has the file, under the same name. Requests
fill the first copy up to its `--parallel`, then go to the next one. A chat
goes back to the copy that has its turns cached. If a node goes offline or
is switched off, its copy is skipped and the other copies take the requests.

Each copy holds its own VRAM, so use this for small models many apps call,
like embeddings or a fast chat model. Turning it on or off reloads Argos's
config; models whose settings did not change keep running. It is skipped
for a model in multi_model mode, which already makes one copy per card.
Saved with the other picks in `prefsFile` (`"spread"`).

## What apps see

Apps see the same model names whichever PC runs a model. The model
list (`/v1/models`) never includes a model's launch command or env, so
apps don't see file paths or flags. Argos's own pages still show them.

## Switch a node off

**Cluster -> Switch off** stops using a node without stopping
it. Models running there unload, and their next request runs on this
machine (or another node in their list). The node keeps sending heartbeats
and stays listed as "switched off". The switch is saved in `prefsFile`;
without one it lasts until Argos restarts. API: `PUT /api/nodes/<name>`
with `{"enabled": false}`.

## What goes wrong

- **The node never shows up:** `argos-node check` on it says why. "wrong
  node token" means the two `ARGOS_NODE_TOKEN`s differ; "nodes are off"
  means Argos has none set. Argos's port must be reachable from that PC.
- **It shows up but nothing runs there:** the model's list does not name
  it (the default is `local` only), or the node has no file with that
  name. Cluster shows "File on" for each model.
- **A model on the node fails to start:** Argos's log shows the node's
  answer, e.g. "model file x.gguf is not in /models on node pc2", or the
  node's `llama-server` output. `ARGOS_NODE_ADVERTISE` must be an address
  the main Argos can reach.
- **The node goes off:** after 20 seconds without a heartbeat its cards
  leave the pool. A model whose list names only offline nodes runs on this
  machine instead. A model running on the node is stopped within a few
  seconds more, so its next request starts it on the next machine in its
  list instead of waiting on a node that does not answer. A request
  already sent to the node when it went quiet still fails.
  Losing the node is not counted as the model crashing: the model log
  says "lost node", and three of those do not stop Argos starting it
  (three real crashes in ten minutes still do). Run the same argos-node
  version as Argos: an older node does not report a clean llama-server
  exit, so that one reads as "lost node".
- **The node comes back:** a model that started somewhere else while the
  node was gone (or switched off), and lists the node first, is unloaded
  once it is idle. Its next request loads it on the node again, so it
  does not keep holding this machine's VRAM. A model in use, or listed in
  `persistent`, stays where it is.
- **Flags that name local devices** (`--device`, `-ts`) are passed as they
  are; the pool picks the node's cards through `HIP_VISIBLE_DEVICES`, so
  leave them out.

The node token lets the holder start `llama-server` with any flags on the
node, so treat it like a password and keep the node's port on your LAN.
