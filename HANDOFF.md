# Handoff: argos

For any model or person picking this repo up without the earlier chats. Written 2026-12-24. Code and docs in this repo win over this page when they differ.

Argos is the model hub: one OpenAI-style address for every model in the house, with a builder page, scheduling and several PCs.

## Read first
- **Read the longer notes too:** this repo's branch `handoff` has its own `HANDOFF.md` with branches, build steps and ordered tasks.
- `AGENTS.md`: layout and rules.
- `docs/` for the feature you touch.
- Handoff share: `memory/argos.md`, `threads/second-pc-heat.md`.

## Where things stand
- 2026-12-24: the December 20 live-only commits are on main now (merge `9e149cd`): VRAM reserve off by default (`pool.reserve`), the setup folder mounted with a launcher for remote-llama/docker-llama (a single-file mount went stale), the Overview Traffic panel, CUDA nodes naming other programs on a card (`pid: host` plus the docker folder read only), CPU models shown on the PC that runs them, and node CPU/RAM on Usage.
- FAITH's main model (`faith-qwen3.6-35b-a3b`, 26 GiB) is set to keep loaded, as Wizard chose on 2026-12-24. It sits on the main server's first MI50 (not the T400), idle at about 31°C after loading. Watch that card's temperature under load, because only one MI50 fan works.
- **The live checkout may get commits that are not on GitHub.** Build on top of the live checkout. Never reset it to this repo. A checked bundle is on the share in `code-only-here/argos/`. One test in them holds a private address: replace it before you push.
- PR 10 (tool list in training prompts, Liquid models) is on `main`, although the branch note says it isn't. That branch also has one unmerged auto-tune fix from `claude/project-thread-c502cl`.
- The second PC's AMD card is locked off in Argos: its blower is broken. The main server's MI50s are not locked, but only one of their fans works, so load no big model there either until Wizard says so.
- Many features were tested with fakes only: auto-tune, checklists, LoRA serving, training, ComfyUI on the MI50.

## Next steps
- The live server has no GitHub login: push from another machine (fetch the live checkout over SSH into a clone, then push).
- After the blower repair: check fans, run a short watched load, then put the card back online on the Nodes page.
- Move the models that hide all GPUs on the second PC to normal placement.
- Build and try the training image on one MI50 when Wizard gives a time.

## Build and check
- `go test ./...` for the engine; `cd builder && pytest` for the builder.

## Don't
- Don't take video memory by killing containers. Ask Argos to unload the model.
- Don't raise the cards' clocks or power cap.
- Don't unload the speech-to-text model or the small Home Assistant model.
- Don't restart a machine's whole model compose project; other services share it.
- Don't put addresses, hostnames, logins, people's names or keys in this repo. Secrets live in environment files on the servers; docs name the variable only.
- Don't deploy, restart or change live settings without Wizard's OK. Tag the running image first so there is a way back.

## The rest of the notes
The full handoff (all systems, live paths, per-topic notes, project memory) is on the homelab NAS share: `HomeLab/handoff/START-HERE.md`. It isn't in this repo because it holds private details.
