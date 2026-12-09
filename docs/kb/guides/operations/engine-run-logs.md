---
title: Engine run logs that survive a crash
summary: Every engine's output is written to disk as it runs, fsynced each second; Logs -> Saved runs keeps the last 5 model runs, benchmarks and checklist runs.
category: guides
tags: [logs, crash, llama-server, remote-llama, benchmark, checklist, persistent, fsync, reset]
config_keys: []
updated: 2026-12-08
---

# Engine run logs that survive a crash

Docker's own logs (and Argos's in-memory log view) are lost when the host
resets. Argos also writes every engine process it starts (llama-server,
whisper-server, ... including the ones `remote-llama` runs over SSH) to a file,
with no buffer and an fsync every second, so a hard reset loses about a second.

Two environment variables on the Argos container control it:

| variable | default | meaning |
| --- | --- | --- |
| `ARGOS_ENGINE_LOG_DIR` | `/data/engine-logs` | where the logs go; empty turns them off |
| `ARGOS_ENGINE_LOG_KEEP` | `5` | files kept in each set |

Three sets, each a folder:

- `model/`: one file per engine start for ordinary requests (written by the engine).
- `bench/`: llama-bench runs, benchmarks against a running model, the quick
  Benchmark button, and one file per auto-tune.
- `checklist/`: one file per checklist run.

A benchmark or checklist that asks an engine model gets that model's output
lines (prefixed `[model-id]`) in its own file for as long as it runs. A file
still being written is never rotated out.

Each file starts with `#argos` header lines: model, start time, launch command,
env (anything that looks like a key, token, password or secret replaced with
`[redacted]`), GPUs and the host's boot id. A clean end adds `#argos ended:` and
`#argos exit:` (`exit status 0`, `signal: killed`, ...).

## Reading them

**Logs -> Saved runs** lists them by set, with status:

- **closed** / **failed**: the process ended and Argos saw how.
- **running**: still being written.
- **never closed**: Argos or the host went down while it ran. If the boot id
  changed, it was a reboot or a reset; the last lines are the last thing the
  engine printed.

Click a row to read it (tail follows a running log), or Download the file.

## What goes wrong

- Mount the folder on a real disk. On Unraid, bind it straight from the cache
  pool (`/mnt/cache/appdata/...:/data/engine-logs`), not `/mnt/user` and not
  inside `docker.img`; a RAM disk loses the log with the crash.
- A model/ file is held under 1 GiB: past it, the older half of the output is
  cut (a note says where) and the header and newest output are kept. A
  benchmark or checklist file just stops growing at 1 GiB.
