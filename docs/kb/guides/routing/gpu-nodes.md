---
title: GPU nodes - use another PC's GPUs from one Argos
summary: Run argos-node on a second PC and the pool plans with its GPUs too, placing each model on the first machine in its list where it fits.
category: guides
tags: [nodes, multi-machine, gpu, remote, placement, pool, mi50, cluster, argos-node]
config_keys: [routing.router.settings.pool.nodes, routing.router.settings.pool.nodes.default, routing.router.settings.pool.nodes.models, routing.router.settings.pool.nodes.prefsFile, routing.router.settings.pool.nodes.launchers]
updated: 2027-01-02
---

# GPU nodes

One Argos can use the GPUs of other PCs. Each other PC runs **argos-node**
next to its own llama.cpp. The main Argos keeps the one `/v1` endpoint your
apps use; it decides where each model runs and forwards to it.

Without nodes, a llama.cpp container on another PC (a Server over SSH) only
changes where `llama-server` starts. The pool still plans with this
machine's cards, so the other PC's VRAM is never counted.

## Two ways to use another PC

The Nodes page switches between them. One is on at a time: they would
compete for the same GPUs.

- **One pool** (this guide): the other PC runs argos-node. Argos picks the
  PC for each profile, and apps see one name.
- **Peers:** the other PC runs its own full Argos. Add it on the Nodes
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
  list. A model is never split across machines.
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

Or pick it per model on **Nodes**. A pick there wins over the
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
connected. It sets the same pick as Nodes, for that one
profile. Only nodes that have the model's file are offered. Save the
preset first; the pick applies on its next load.

## Let Argos pick the PC (Any PC)

Pick **Any PC: Argos picks the best one** in a profile's **Runs on**, or on
the Nodes page for one profile. To make it the rule for every profile with
no pick of its own, set **Default for profiles** on the Nodes page (saved
in the prefs file as `"default": ["auto"]`; in a config list the word is
`auto`).

Each time the profile loads, Argos looks at every PC that has its file and
room for it, and picks:

1. the one where it writes fastest, measured from its real answers there
   (16 tokens or more), divided by the requests that PC is already answering;
2. within 10% of each other: the PC running fewer models;
3. then the PC with the most free VRAM.

**Priority.** Under Default for profiles, each PC has a rank: First, High,
Neutral (the default), Low, Last (saved as `"priority"` in the prefs file).
Any PC only looks at the highest-ranked PCs that have the file and room;
the steps above choose between PCs of the same rank. A model too big for a
first-ranked PC goes to the next rank down.

Placement is per PC first, then per GPU: once a PC wins, the model goes on
its card with the fewest models and the most room, or over several of its
cards when it is too big for one.

A PC the profile never ran on counts as the middle of the others, so it gets
tried. Speeds show in the Nodes table's **Speed** column. What goes wrong:
speeds live in memory, so a restart learns them again; a loaded model stays
where it is until it unloads, so a faster PC freeing up does not move it; and
it never evicts a model on one PC while another PC has room.

## Copy a missing model to the PC that needs it

Turn on **Copy missing models** on the Nodes page (off by default). When a
profile is placed on a node that lacks its model, vision (mmproj), draft or
LoRA file, Argos sends the file there, then starts the model. It comes from
this machine's models folder, or is passed on from a node that has it and
takes files itself.

Each node that should take files needs, in its `.env`:

```sh
MODELS_MODE=rw                                  # Docker mounts /models read-only otherwise
ARGOS_NODE_COPY_URL=http://10.0.0.2:8089        # optional: this PC's direct-link address
```

Rebuild argos-node after changing it. Without `ARGOS_NODE_COPY_URL` files go
to `ARGOS_NODE_ADVERTISE`, so set it when a faster direct link has its own
address. A node you don't want written to keeps `MODELS_MODE=ro` or sets
`ARGOS_NODE_COPY=off`.

- The node must still be in the profile's list (**Runs on**), or the profile
  set to Any PC. Any PC copies only when no PC that has the file has room.
- The first request waits for the copy. The model's log shows how far it is.
  Unloading the model cancels it.
- A file is copied only when the node keeps 2 GiB free after it. Nothing is
  deleted to make room, and no file is overwritten.
- Files are copied to nodes only, not back to this machine.

API: `PUT /api/nodes/copy` with `{"enabled": true}`.

## Different settings on one PC

One profile can run with other flags on a smaller card. In the Builder, open
**Settings per PC** under Runs on. Write only what differs, for example
`--n-cpu-moe 23 --no-mmproj-offload`, and the GiB it needs with those flags
(Argos uses that number to decide whether it fits there). A flag replaces the
profile's own; `!--mlock` takes one out. Model files and the port cannot
differ. It applies on the next load, and not to a model split across PCs.

API: `PUT /api/nodes/settings` with
`{"model": "...", "machine": "pc2", "flags": "--n-cpu-moe 23", "vram_gib": 14.9}`
(empty `flags` and `0` remove it; `machine` may be `local`).

## Split one model across PCs (RPC)

For a model too big for any one PC. Pick **Split across PCs: this machine +
pc2** in Runs on (or on the Nodes page). llama-server runs on this machine
and borrows the other PCs' GPUs through llama.cpp's RPC backend: one copy,
its layers spread over every card, in proportion to free memory.

What it needs:

- llama.cpp built with `-DGGML_RPC=ON` on both ends: this machine's
  llama-server, and `ggml-rpc-server` on each node (argos-node finds it on
  the PATH or next to llama-server, or set `ARGOS_NODE_RPC_SERVER`). The
  Nodes page shows **lends GPUs over RPC** on a node that has it.
- The model file only on this machine. The node gets the weights over the
  network on the first load and caches them (`ARGOS_NODE_RPC_CACHE=off` to
  stop that).
- `ARGOS_NODE_RPC_HOST` on the node: the address of the fast link (a direct
  10G cable, say). ggml-rpc-server has **no login**: anything that reaches
  that port can use the GPUs. argos-node only starts it while a split model
  is loaded, and only on that address. Keep it off networks you don't trust.

In Docker (`docker/node/compose.yaml`) set `RPC_LINK_IP` in the node's
`.env` to the link's address on that PC: the server listens inside the
container on a fixed port (`RPC_PORT`, default 50052), published on that
address only, so each node lends to one split model at a time.

What goes wrong: every token crosses the link, so it is slower than the same
model on one PC (latency matters more than bandwidth); if a node goes away
the model stops and loads again on the PCs that are left; a node without an
RPC server is left out of the split. `ARGOS_NODE_RPC=off` stops a node
lending its GPUs.

## Take a PC or a GPU offline

For a card that must not be used at all, such as one with a broken fan.
On **Nodes**, press **Take offline** on the PC's node or on one GPU. This
PC's own GPUs have the button too. You can give a reason.

- Models running there unload at once.
- A model that can run on another GPU goes there. It is not tried on a GPU
  it is too big for. It can still push other idle models off that GPU, like
  any load.
- A selector passes over a target that has nowhere to run and uses the next
  one, `pin` selectors included.
- A model with nowhere else to run gets a 503 that names what is offline and
  the reason. It is not started with its own command.
- Models that run on the CPU keep going, also on that PC.
- It is saved in `prefsFile`, so it survives a restart.

**Switch off** is weaker: Argos stops placing models on the node, but a
model may still start with its own command. If that command is
`remote-llama <backend>` over SSH, it can land on the same card.

Offline stops those commands when Argos knows which PC the backend uses. A
backend named like the node is matched by itself. Name any other one:

```yaml
routing:
  router:
    settings:
      pool:
        nodes:
          launchers:
            pc2: [pc2rocm]     # remote-llama pc2rocm ... uses pc2's GPU
```

The API: `PUT /api/nodes/offline` with
`{"target": "pc2", "offline": true, "note": "fan broken"}`. The target is a
node (`pc2`), one of its GPUs (`pc2:0`) or a GPU of this PC (`0`).

What goes wrong: it only stops what this Argos starts. Another app or
container on that PC can still use the card. A command that reaches the PC
some other way (its own `ssh`, `docker exec`) is not recognised. A backend
that Argos can't match is listed on the Nodes page while something is
offline. Only the pool router has this.

### NVIDIA cards (P4, T400) next to the MI50s

One argos-node drives one backend, so a PC's NVIDIA card gets a second
node of its own. `docker/node/compose.cuda.yaml` is that node: copy
`docker/node/.env.cuda.example` to `.env.cuda`, give it its own
`ARGOS_NODE_NAME` (`pc1-p4`, `pc2-t400`), `NODE_PORT` (8090) and `RPC_PORT`
(50053), and the card as nvidia-smi numbers it (`NVIDIA_GPU`). Then:

```sh
docker compose -f docker/node/compose.cuda.yaml --env-file docker/node/.env.cuda up -d --build
```

It builds llama.cpp itself (`docker/node/cuda.Dockerfile`, CUDA 12.8, RPC on,
for the P4 and T400), because the official `server-cuda` image has no
ggml-rpc-server. It needs the NVIDIA Container Toolkit on the host. The node
reads its card with nvidia-smi, and argos-node copies the GPU pick into
`CUDA_VISIBLE_DEVICES`. What goes wrong: CUDA 13 can't build for the P4
(Pascal), so keep `CUDA_VERSION` at 12.x; a small card (the T400 has 4 GB)
only takes a few layers, and a split runs at the speed of its slowest card.

## A load that fails

If a profile fails to load on one PC (out of memory, a crash at start), its
waiting requests try the next PC in its list, or the next best one for Any
PC, instead of getting the error. That PC is tried last for 5 minutes. When
every PC fails, the requests get the error. A split model is not retried
elsewhere.

## Run one profile on several PCs at once

Pick **All at once** in a profile's Runs on (or on the Nodes page). Argos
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

**Nodes -> Switch off** stops using a node without stopping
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
  name. Nodes shows "File on" for each model.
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

## Seeing each PC's GPUs

The builder reads every online node's cards (and, in peers mode, each peer's
own Argos at `<peer url without /v1>/api/performance`, with its key) on each
telemetry reading and keeps them in `node_gpu_samples` and `node_gpu_hourly`.

- The header shows a group per PC: its cards, its GPU watts, and `Σ all` for
  every PC together. Click a card's name to rename it (`pc2:0`).
- Usage → GPU has a PC picker (Every PC, This PC, each node), a power and VRAM
  tile per PC, and PC names on every line and table row.
- Logs groups the running models by the PC they run on and has a PC picker.

What goes wrong: a node that is offline, or a peer that does not answer, drops
out of the header after 30 seconds. A peer is retried a minute after it fails.
CPU and RAM charts are still this PC's only.

## Which PC is it on? (Schedule → Live)

With a node or a peer, Schedule → Live labels everything with its PC. Each PC
has its own colour, and the same colour shows wherever that PC is named.

- **By PC** (the default) gives each PC its own section: its GPUs, its CPU and
  RAM, how many models run there, and how many requests it is answering.
- **All together** puts every GPU in one row. Each card shows its PC's tag.
- A card's name is `GPU <n> · <model>`, for example `GPU 0 · MI50`. A PC with
  two nodes on it also shows the node: `GPU 0 · T400 · node pc2-t400`.
- The Models, Working now and Requests tables have a **Runs on** column. The
  Requests card can show every PC's requests or only one PC's.
- Click the This PC tag to give it a name (it is saved as `@this` with the GPU
  names).

Two nodes reached at the same address (an MI50 node and a CUDA node on one
PC) show as one PC, named after the node whose name the others start with. A
node at the address you opened Argos on counts as This PC.

The engine saves where each request ran (`cards` in the activity metadata:
`0,1`, `pc2:0` or `cpu`). What goes wrong: requests from before this was
added, or from an engine older than the builder, show where the model is now,
greyed out. A node behind a different address than its PC's other node (two
network cards) shows as a PC of its own.
