---
title: RPC workers - split one model across PCs or mixed GPUs
summary: Let a model use rpc-server devices on another PC, or an NVIDIA card next to MI50s, by adding --rpc when it starts. Slower, but bigger models fit.
category: guides
tags: [rpc, rpc-server, multi-machine, split, cluster, nvidia, mixed-gpu, mi50, argos-node, pool]
config_keys: [routing.router.settings.pool.rpc, routing.router.settings.pool.rpc.workers, routing.router.settings.pool.rpc.models]
updated: 2026-12-10
---

# RPC workers

llama.cpp's RPC backend lets one `llama-server` use devices on other
machines. Each lending machine runs `ggml-rpc-server` (called `rpc-server` in
older builds), and the server that holds the model adds
`--rpc host:port,...`. Weights and KV cache are spread over the local cards
and the remote ones.

Use it when **one model is too big** for this machine. For a model that
fits on one machine, use [GPU nodes](gpu-nodes.md) instead. Nodes run the
whole model on the other PC, which is much faster than splitting it over
the network.

RPC is also the way to add a card this llama.cpp cannot drive. For example,
a CUDA `rpc-server` on an NVIDIA P4 can lend its 8 GB to a model on the ROCm
build that drives the MI50s.

## Set it up

1. **Build llama.cpp with RPC on both ends** (`-DGGML_RPC=ON`). The
   mx-llama.cpp-Rocm10 gfx906 images include it and ship `ggml-rpc-server`
   in `/app`. Check with `llama-server --help | grep -- --rpc`.

2. **Start the rpc-servers.** On a PC that already runs argos-node, let the
   node run them and restart them if they exit:

   ```sh
   # docker/node/.env on pc2
   ARGOS_NODE_RPC=50052=ROCm0        # or 50052 for every device it finds
   RPC_PORTS=50052-50053             # published by docker/node/compose.yaml
   RPC_BIND=192.168.20.6             # this PC's LAN address
   ```

   The worker is then called `pc2/50052`. It is listed under
   **Servers -> GPU nodes -> RPC workers** with a dot that shows whether it
   answers. For a card in a different image (a CUDA card), run
   `ggml-rpc-server -H 0.0.0.0 -p 50053 -d CUDA0` in a CUDA llama.cpp
   container and name it in `workers`.

3. **Say which models use which workers:**

```yaml
routing:
  router:
    use: pool
    settings:
      pool:
        rpc:
          workers:
            p4: 127.0.0.1:50053                         # CUDA rpc-server on this PC
            t400: {address: 192.168.20.6:50054, gib: 3}
          models:
            qwen3-235b: ["pc2/50052", "p4"]
```

When `qwen3-235b` starts on this machine, Argos checks that each worker
answers and adds `--rpc 192.168.20.6:50052,127.0.0.1:50053`. llama.cpp
splits by free memory. Add `-ts` / `--tensor-split` to the model's command
to choose the split yourself. llama.cpp puts the RPC devices first, in
`--rpc` order, then this machine's cards.

## How the pool counts it

The pool only sees this machine's cards (and the cards of nodes). Give a
worker a `gib`, and the pool counts that much less of each model that uses
it on this machine's cards. A worker without `gib` changes nothing. In that
case, set the model's `vram` to the part that stays here, or the pool may
think the model does not fit. A node's rpc-server uses the node's VRAM, and
the node reports that use, so the pool sees it when it places other models
on that node.

## What goes wrong

- **Slow.** Every token crosses the network. On 1 GbE expect prompt
  processing and generation to be several times slower than the same model
  on local cards. It makes a model fit; it does not make it fast.
- **A worker is down:** the model starts without it, and the log says
  `rpc: <model> starts without worker ...`. If the model then does not fit,
  loading fails with an out-of-memory error. Check the worker under
  Servers -> GPU nodes.
- **`--rpc` is ignored or rejected:** that llama-server was built without
  RPC. Rebuild it with `-DGGML_RPC=ON`.
- **A version mismatch:** rpc-server and llama-server must come from
  compatible llama.cpp builds. A mismatch fails at connect with a protocol
  version error. Rebuild both from the same tree.
- **The model went to a node:** RPC is only added when the model runs on
  this machine. Keep models that use workers on `local` in `nodes.models`.
- **A hand-written `--rpc` in `cmd`:** Argos leaves the command alone and
  does not add the workers.

rpc-server has **no password**. Anyone who reaches its port can use the
GPU and send it data. Keep the ports on your LAN, and never forward them.
Publish them on the LAN address only (`RPC_BIND`), or set
`ARGOS_NODE_RPC_HOST` outside Docker.
