# HANDOFF: Argos

State on 2026-12-24. Read this, then `AGENTS.md` (it is binding) and `docs/development.md`.

## What this is

One OpenAI-compatible `/v1` endpoint for all local models, with a launch command builder, GPU scheduler and benchmarks. Go engine (`internal/`, `cmd/`), Python builder (`builder/src`), Svelte UI (`ui/`). It began as a llama-swap fork. Default branch: `main`.

## State

- `main` = `8a1223ef5` (take a PC or a GPU offline, PR 9). `handoff` = `main` + PR 10 + the auto-tune branch below + this file. The builder tests for both pass together (`test_autotune.py`, `test_train.py`).
- **PR 10 is on `handoff`, but open and not merged into `main`**: Train puts the tool list in the training prompt, and Liquid LFM2/LFM3 layers are trained too. 2 files, 10 of 10 tests in `tests/test_train.py` pass. Not checked: whether the pinned transformers 5.24.1 loads LFM3-VL, and whether the image's GGUF converter knows LFM3 (llama.cpp needs b11960 or newer). It came from another piece of work, so confirm with the owner before merging.
- llama-swap fixes are ported up to v282 (`ec7239b`). Upstream was at v285 on 2026-12-20.

## Branches with commits that main lacks

| Branch | What | Suggestion |
|---|---|---|
| `claude/project-thread-i4e59j` | PR 10 | On `handoff`. Review, then merge into `main` |
| `claude/project-thread-c502cl` | Auto-tune measures a too-slow default again (1 commit, 3 files) | On `handoff`. Review, then merge into `main` |
| `schedule-panel-move` | Companion flags for an MTP draft with `--split-mode tensor` (3 commits, November) | Check if main already has it, else port |
| `claude/project-thread-m3r173` | Closed PR 6, an earlier take on RPC and multi-PC | Ignore, main has its own version |

`claude/project-thread-gfkjo1` and `-v6x6r1` were squash-merged, so ignore their "ahead" count.

## Build and test

- `make test-dev` after Go changes, `make test-ui` after `ui/` changes, `make test-all` before a commit.
- Run the stack: `bash setup/setup.sh && docker compose up -d --build`, then http://localhost:8080.

## Next tasks, in order

1. Decide PR 10 (above).
2. **Test multi-PC on the real PCs.** `argos-node`, "Runs on" / "Any PC", RPC split and GPU offline were only tested against simulators. There is no `compose.cuda.yaml` yet for the NVIDIA cards.
3. **Serving benchmark.** Add eugr/llama-benchy (MIT) as a serve test: concurrency, depth, prefix cache, time to first token over `/v1/chat/completions`. Run it from the builder and parse its JSON. Watch its heavy dependencies and its need for a tokenizer name. Recommended, not yet approved by the owner. Today's benchmarks live in `builder/src/bench.py`.
4. **Auto-tune should sweep `-ub 1024/2048`** (with `-b` at least as large) for MoE models with 128 or more experts: `builder/src/autotune.py`, `builder/src/ttft.py`. One 35B MoE went from 292 to 826 t/s prefill between `-ub 512` and `-ub 2048`, with some experts on the CPU.
5. Check the GPU power caps, tokens per watt and System RAM card on real hardware.
6. Port llama-swap changes after v282 by hand.
7. Open question for the owner: should the `/v1/models` server folder follow the PC a profile runs on?

## Traps

- No shared git history with llama-swap. Port commit by commit with `git apply --check`. Skipped on purpose: `ec7239b` (Argos tolerates unknown group members), `d489949`, `73b5424`, and the upstream auth rework.
- Power writes go through fan-bridge, because Argos sees a read-only `/sys`.
- Current llama.cpp has no `--mlock`. Locking is `-lm mlock`.
- `/v1/models` lists profile names only, not machine names.

## Rules

- `AGENTS.md`: allowed technologies, commit format, and a new config option needs a guide in `docs/kb/guides/`. A pull request branch needs the file `I_DID_NOT_READ_CONTRIBUTING.md` (it is already on main).
- No IP addresses, server paths or tokens in this public repo.
