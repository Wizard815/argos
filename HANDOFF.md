# HANDOFF: Argos

State on 2026-12-24. Read this, then `AGENTS.md` (it is binding) and `docs/development.md`.

**Which branch to start from:** `handoff`. Finished work goes from there to `main`, see "Branches and pull requests".

## What this is

One OpenAI-compatible `/v1` endpoint for all local models, with a launch command builder, GPU scheduler and benchmarks. Go engine (`internal/`, `cmd/`), Python builder (`builder/src`), Svelte UI (`ui/`). It began as a llama-swap fork. Default branch: `main`.

## State

- `main` has PR 9 (take a PC or a GPU offline) and PR 10 (training: the tool list goes into the prompt, Liquid LFM2/LFM3 layers are trained). PR 11 added an auto-tune fix: a too-slow default is measured again.
- Not checked for PR 10: whether the pinned transformers 5.24.1 loads LFM3-VL, and whether the image's GGUF converter knows LFM3 (llama.cpp needs b11960 or newer).
- llama-swap fixes are ported up to v282 (`ec7239b`). Upstream was at v285 on 2026-12-20.

## Branches and pull requests

The owner's rule, 2026-12-25: **`handoff` is the place to work from. Finished work goes from `handoff` to `main`.**

- **Local models build this project from now on.** Claude joins only when the owner asks.
- **Working:** make a branch from `handoff` for each task. Merge it into `handoff` yourself and push, with no need to wait for
  anyone. Half-done work may sit there, but it must not break the build or the tests. Never force-push `handoff`.
- **Finished** means the whole task is done and its tests pass. Then open a pull request into `main`. **The owner merges it.** Never
  push to `main`, never merge into it yourself, and never go around the review rule.
- **Keep half-done work out of that pull request.** Do not open it from `handoff` itself, because that would bring everything in
  `handoff` along. Make a clean branch and copy over only the finished task's commits:

  ```bash
  git fetch origin
  git log --oneline --no-merges origin/main..origin/handoff   # find the task's commits
  git checkout -b finished/<task> origin/main
  git cherry-pick -x <commit> <commit>                       # oldest first
  git diff --stat origin/main                                 # only this task's files may show
  ```

  Run the tests again on this branch, then push it. If a commit does not apply because it needs other unfinished work, finish
  that work first. To make this easy, name the task in every commit message, and put changes to this file in commits
  of their own.
- **After the owner merges,** bring `handoff` level: `git checkout handoff && git pull && git merge origin/main`, then push.
- The Go and UI checks on GitHub run only for pull requests into `main`. Before you merge into `handoff`, run
  `make test-all` yourself.

## Branches with commits that main lacks

| Branch | What | Suggestion |
|---|---|---|
| `schedule-panel-move` | Adds `--device-draft` to an MTP draft with `--split-mode tensor` (3 commits, November) | **Do not port.** The llama.cpp fork now ignores `--device-draft` for that combination, because it made the server abort (its commit `ba898e4fc`). This branch would add the flag back |
| `claude/project-thread-m3r173` | Closed PR 6, an earlier take on RPC and multi-PC | Ignore, main has its own version |

`claude/project-thread-gfkjo1` and `-v6x6r1` were squash-merged, so ignore their "ahead" count.

## Build and test

- `make test-dev` after Go changes, `make test-ui` after `ui/` changes, `make test-all` before a commit.
- Run the stack: `bash setup/setup.sh && docker compose up -d --build`, then http://localhost:8080.

## Next tasks, in order

1. Check PR 10 with a real LFM3 model (above).
2. **Test multi-PC on the real PCs.** `argos-node`, "Runs on" / "Any PC", RPC split and GPU offline were only tested against simulators. The NVIDIA cards use `docker/node/compose.cuda.yaml`.
3. **Serving benchmark.** Add eugr/llama-benchy (MIT) as a serve test: concurrency, depth, prefix cache, time to first token over `/v1/chat/completions`. Run it from the builder and parse its JSON. Watch its heavy dependencies and its need for a tokenizer name. **Approved by the owner on 2026-12-24: build it.** Today's benchmarks live in `builder/src/bench.py`.
4. **Auto-tune should sweep `-ub 1024/2048`** (with `-b` at least as large) for MoE models with 128 or more experts: `builder/src/autotune.py`, `builder/src/ttft.py`. One 35B MoE went from 292 to 826 t/s prefill between `-ub 512` and `-ub 2048`, with some experts on the CPU.
5. Check the GPU power caps, tokens per watt and System RAM card on real hardware.
6. Port llama-swap changes after v282 by hand.
7. **`/v1/models`: the server folder follows the PC a profile runs on.** Approved by the owner on 2026-12-24. Models are grouped under the PC that runs them. Today `server_of()` in `builder/src/model_groups.py` works the folder out from the launch command (`llamacpp-rocm`, `llamacpp-cuda`), so it does not know the PC. Decide what "Any PC" profiles show. Names that apps have already saved must keep working (`resolve()` and `strip_prefix()`). Extend `builder/tests/test_model_groups.py`.
8. **License: PolyForm Shield 1.0.0** since PR 13 (2026-12-24), MIT before that. PR 13 moved the llama-swap MIT notice from `LICENSE.md` to `licenses/llama-swap-MIT.txt` and put the kelindar/event MIT notice (for `internal/event`) beside it. Keep both notices. The last MIT commit on `main` before the decision is `12f57ff04`.

## Traps

- No shared git history with llama-swap. Port commit by commit with `git apply --check`. Skipped on purpose: `ec7239b` (Argos tolerates unknown group members), `d489949`, `73b5424`, and the upstream auth rework.
- Power writes go through fan-bridge, because Argos sees a read-only `/sys`.
- Current llama.cpp has no `--mlock`. Locking is `-lm mlock`.
- `/v1/models` folders name the kind of server, not the PC (task 7).

## Rules

- `AGENTS.md`: allowed technologies, commit format, and a new config option needs a guide in `docs/kb/guides/`. A pull request branch needs the file `I_DID_NOT_READ_CONTRIBUTING.md` (it is already on main).
- No IP addresses, server paths or tokens in this public repo.

## The live setup
- 2026-12-24: the December 20 live-only commits are on main now: VRAM reserve off by default (`pool.reserve`), the setup folder mounted with a launcher for remote-llama/docker-llama (a single-file mount went stale), the Overview Traffic panel, CUDA nodes naming other programs on a card (`pid: host` plus the docker folder read only), CPU models shown on the PC that runs them, and node CPU/RAM on Usage. The private address in a test was replaced.
- FAITH's main model (`faith-qwen3.6-35b-a3b`, 26 GiB) is set to keep loaded, as Wizard chose on 2026-12-24. It sits on the main server's first MI50 (not the T400), idle at about 31°C after loading. Watch that card under load: only one MI50 fan works.
- Build on top of the live checkout. Never reset it to this repo: it may get commits before GitHub does.
- The second PC's AMD card is locked off in Argos: its blower is broken. The main server's MI50s are not locked, but only one of their fans works, so load no big model there either until Wizard says so.
- Many features were tested with fakes only: auto-tune, checklists, LoRA serving, training, ComfyUI on the MI50.

### Next for the live setup
- The live server has no GitHub login: push from another machine (fetch the live checkout over SSH into a clone, then push). Check for keys and private addresses first.
- After the blower repair: check fans, run a short watched load, then put the card back online on the Nodes page.
- Move the models that hide all GPUs on the second PC to normal placement.
- Build and try the training image on one MI50 when Wizard gives a time.

## Don't
- Don't take video memory by killing containers. Ask Argos to unload the model.
- Don't raise the cards' clocks or power cap.
- Don't unload the speech-to-text model or the small Home Assistant model.
- Don't restart a machine's whole model compose project; other services share it.
- Don't put addresses, hostnames, logins, people's names or keys in this repo. Secrets live in environment files on the servers; docs name the variable only.
- Don't deploy, restart or change live settings without Wizard's OK. Tag the running image first so there is a way back.

## The rest of the notes
The full handoff (all systems, live paths, per-topic notes, project memory) is on the homelab NAS share: `HomeLab/handoff/START-HERE.md`. It isn't in this repo because it holds private details.
