---
title: rocm-smi and nvidia-smi without installing them in Argos
summary: Argos reads AMD cards from the kernel with no tools, and can run rocm-smi or nvidia-smi on a server it reaches over SSH, such as your llama.cpp container.
category: guides
tags: [rocm-smi, nvidia-smi, gpu-tools, sysfs, ssh, servers, performance, vram, image-size]
updated: 2026-12-06
---

# rocm-smi and nvidia-smi without installing them in Argos

Argos does not need rocm-smi, nvidia-smi or a ROCm of its own.

- **AMD, no tools at all.** Argos reads the kernel's files in
  `/sys/class/drm`: VRAM, busy %, edge, hotspot and HBM temperatures, power
  and fan. Every container can see them with no GPU passed in.
- **The tool on a server.** Your llama.cpp container (Mode 3) already has
  rocm-smi or nvidia-smi and sshd. Argos can run them there.

## Run them on a server

1. Servers: the server has a key and **Check** says connected. Check now also
   notes where rocm-smi and nvidia-smi are on it.
2. Settings -> GPU tools -> **Run them on**:
   - **Auto** (default): Argos' own tool when it has one, else the first
     connected server that has it.
   - **Only Argos' own**: never a server.
   - **a server's name**: always that one, unless its Check stops passing.
3. Restart Argos once after the first change, so the engine picks it up.

Argos writes a small script per tool into `/data/gpu-tools/bin`
(`ARGOS_GPU_TOOLS_DIR`) that runs the tool over SSH and prints what it
prints. That folder is last on PATH for the engine and the builder, so the
Performance page, the VRAM pool and the raw monitor (it shows `llamacpp$
rocm-smi`) all use it with nothing else to set. Calls
share one SSH connection for two minutes, so polling every few seconds does
not log in each time. That connection's socket lives in the container's temp
folder (`/tmp/argos-ssh-cm`, or `ARGOS_SSH_CONTROL_DIR`), not in `/data`.

## What goes wrong

- **"Failed to connect to new control master".** The stand-ins were written
  by an older Argos that kept the SSH socket in `/data/gpu-tools/bin`. A
  socket cannot live on a FUSE or network share such as Unraid's `/mnt/user`.
  Update, then press **Check** on the server (or restart Argos) so the
  stand-ins are written again.

- **The server sees fewer cards.** rocm-smi there lists only the GPUs passed
  into that container. Give it all of them, or pick a server that has them.
- **Readings stop when the server is down.** A failed Check removes the
  script. The engine keeps the source it picked at start, so restart Argos
  to fall back to the kernel files.
- **Check finds no rocm-smi.** An SSH login often lacks the PATH the image
  sets. Check also looks in `/opt/rocm/bin`, `/usr/bin` and
  `/usr/local/bin`. Elsewhere, link it into one of those.
- **Power caps through the server.** GPU power's **auto** never writes
  through the server's rocm-smi. Set Settings -> GPU power -> Write through
  to `rocm-smi` to allow it; that container must run as root with the GPUs
  writable.
- **NVIDIA without a server.** The NVIDIA runtime mounts the host's
  nvidia-smi in: `--runtime=nvidia`, `NVIDIA_VISIBLE_DEVICES=all`,
  `NVIDIA_DRIVER_CAPABILITIES=utility`. The image does not grow.
