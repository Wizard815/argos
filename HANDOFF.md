# Handoff: argos

For any model or person picking this repo up without the earlier chats. Written 2026-12-24. Code and docs in this repo win over this page when they differ.

Argos is the model hub: one OpenAI-style address for every model in the house, with a builder page, scheduling and several PCs.

## Read first
- **Read the longer notes too:** this repo's branch `handoff` has its own `HANDOFF.md` with branches, build steps and ordered tasks.
- `AGENTS.md`: layout and rules.
- `docs/` for the feature you touch.
- Handoff share: `memory/argos.md`, `threads/second-pc-heat.md`.

## Where things stand
- **The live checkout has commits that are not on GitHub.** Build on top of the live checkout. Never reset it to this repo. A bundle of those commits is meant to be on the share in `code-only-here/`.
- PR 10 (tool list in training prompts, Liquid models) is on `main`, although the branch note says it isn't. That branch also has one unmerged auto-tune fix from `claude/project-thread-c502cl`.
- One PC's graphics card is switched off in Argos (Nodes page) until its blower is repaired.
- Many features were tested with fakes only: auto-tune, checklists, LoRA serving, training, ComfyUI on the MI50.

## Next steps
- Bring the live-only commits to GitHub: compare, clean out private details, then push.
- After the blower repair: check fans, run a short watched load, then put the PC back online on the Nodes page.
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
