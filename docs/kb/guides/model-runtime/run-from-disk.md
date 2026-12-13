---
title: Run a small model from disk (low RAM)
summary: Keep an embedder or reranker on NVMe instead of in RAM with the builder's Run from disk switch, what mmap and mlock do, and how to add a hard memory cap.
category: guides
tags: [mmap, no-mmap, mlock, cache-ram, ram, nvme, disk, embedding, reranking, low-ram, memory-cap]
updated: 2026-12-12
---

# Run a small model from disk (low RAM)

llama.cpp memory-maps the model file by default (`--mmap`). The weights are
read from disk as they are used and sit in the page cache, not in the
server's own memory. When something else needs RAM, the OS drops those pages
and reads them from disk again later. On NVMe that is fast enough for small
embedders and rerankers in batch jobs.

## The switch

Builder -> System RAM -> **Run from disk (low RAM)**. It:

- keeps the memory map on (removes `--no-mmap`, and `-lm dio` / `-lm mlock`),
- turns locking off (removes `--mlock`, `-lm mmap+mlock` becomes `-lm mmap`),
- sets `--cache-ram 0`, so no processed prompts are kept in RAM.

```yaml
models:
  embed-disk:
    cmd: |
      llama-server -m /models/qwen3-embedding-0.6b.gguf --port ${PORT}
      --embedding --pooling last -ngl 0 --cache-ram 0
```

Turning it off puts back the prompt cache, load mode, `--no-mmap` and
`--mlock` it removed.

## The flags

| Flag | What it does | For running from disk |
|---|---|---|
| `--mmap` | Map the file; weights live in the page cache. The default. | keep on |
| `--no-mmap` | Read the whole file into the server's own RAM. | off |
| `--mlock` (`-lm mlock`, `-lm mmap+mlock`) | Pin the model in RAM so it is never swapped or dropped. | off |
| `--cache-ram` | RAM for processed prompts (default 8192 MiB). | 0 |

## What goes wrong

- **Chat models get slow.** Each token reads all the weights. In a test on
  NVMe, a 0.6B chat model fell to 1-2 tokens a second. The builder warns when
  the command has no `--embedding` or `--reranking`.
- **Embedders lose some speed.** A 0.6B embedder or reranker kept 30-73% of
  its RAM speed. Fine for a nightly embed, not for live search.
- **Some ROCm builds hang on mmap.** That is why some profiles use `-lm dio`.
  If the model hangs at load after turning the switch on, turn it off again.
- **With free RAM it all stays cached.** The OS only reads from disk again
  when it needs the RAM. That is the point: the RAM is yours when you need it.

## A hard cap

Argos sets no memory limit on the servers it starts. To force one, cap the
process outside the command:

- a model in its own container: `docker run --memory=600m ...`
- a host with systemd: `systemd-run --scope -p MemoryMax=600M llama-server ...`

Under a cap the server keeps re-reading weights from disk instead of holding
them. Too low a cap and it thrashes, so start at about the file size plus a
few hundred MiB.
