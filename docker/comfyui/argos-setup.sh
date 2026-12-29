#!/bin/bash
# Runs before the image's own entrypoint: installs the custom nodes Argos's
# workflows need (once, into /data), then hands over to ComfyUI.
set -euo pipefail

DATA="${PERSISTENCE_PATH:-/data}"
NODES="$DATA/custom_nodes"
VENV="$DATA/${VENV_NAME:-venv}"

# ComfyUI-3D-rocm: TripoSG (mesh) + Hunyuan3D-2.1 Paint (PBR texture), no CUDA builds.
# Pinned: bump the commit on purpose, after reading what changed.
REPO_3D="https://github.com/TwelveNights/ComfyUI-3D-rocm"
COMMIT_3D="712acffbea502941a3be986f25e69b007b98afc1"

mkdir -p "$NODES" "$DATA/models/background_removal" "$DATA/models/loras" "$DATA/models/checkpoints"

# 3D texture painting imports pymeshlab, which needs system GL libraries the
# image doesn't ship ("libGL.so.1: cannot open shared object file"). They live
# in the container, not /data, so this runs again after a recreate. A failure
# only costs 3D painting, so ComfyUI still starts.
if ! ldconfig -p | grep -q 'libGL\.so\.1' || ! ldconfig -p | grep -q 'libOpenGL\.so\.0'; then
  echo "argos-setup: installing GL libraries for 3D painting"
  if ! { apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends libgl1 libopengl0 libglib2.0-0 >/dev/null; }; then
    echo "argos-setup: could not install the GL libraries; 3D painting will fail until they are"
  fi
fi

# The image's entrypoint copies its own folders into /data on every start and
# creates the venv only if missing; make the venv now so pip installs land in it.
if ! [ -e "$VENV/bin/activate" ]; then
  python3 -m venv "$VENV" --system-site-packages
fi
# shellcheck disable=SC1091
source "$VENV/bin/activate"

if ! [ -d "$NODES/ComfyUI-3D-rocm/.git" ]; then
  echo "argos-setup: installing ComfyUI-3D-rocm $COMMIT_3D"
  git clone -q "$REPO_3D" "$NODES/ComfyUI-3D-rocm"
fi
cur="$(git -C "$NODES/ComfyUI-3D-rocm" rev-parse HEAD)"
if [ "$cur" != "$COMMIT_3D" ]; then
  git -C "$NODES/ComfyUI-3D-rocm" fetch -q origin
  git -C "$NODES/ComfyUI-3D-rocm" checkout -q -- vendor/hy3dpaint/utils/attention_utils.py
  git -C "$NODES/ComfyUI-3D-rocm" checkout -q "$COMMIT_3D"
  rm -f "$VENV/.argos-3d-reqs"
fi
if [ "$(cat "$VENV/.argos-3d-reqs" 2>/dev/null)" != "$COMMIT_3D" ]; then
  # none of these ask for a torch, so the image's ROCm PyTorch stays
  pip install -q -r "$NODES/ComfyUI-3D-rocm/requirements.txt"
  echo "$COMMIT_3D" > "$VENV/.argos-3d-reqs"
fi

# Hunyuan3D paint's multiview attention builds one query x key table (33.75 GiB
# at 6 views), more than an MI50 holds, because gfx906 PyTorch has no
# memory-efficient attention. Splitting the queries gives the same result a few
# rows at a time (softmax is per query row). Applied to the node's own helper;
# ARGOS_SDPA_CHUNK sets the rows per piece.
ATTN="$NODES/ComfyUI-3D-rocm/vendor/hy3dpaint/utils/attention_utils.py"
python3 - "$ATTN" <<'PY' || echo "argos-setup: could not patch 3D painting attention; painting may run out of VRAM"
import sys

path = sys.argv[1]
src = open(path).read()
if "_argos_chunked_sdpa" not in src:
    call = "F.scaled_dot_product_attention(query, key,"
    if call not in src:
        sys.exit("attention_utils.py has changed: no call to patch")
    src = src.replace(call, "_argos_chunked_sdpa(query, key,")
    src += """

def _argos_chunked_sdpa(q, k, v, attn_mask=None, dropout_p=0.0, is_causal=False, **kwargs):
    import os

    import torch

    rows = int(os.environ.get("ARGOS_SDPA_CHUNK", "1024"))
    if attn_mask is not None or is_causal or rows <= 0 or q.shape[-2] <= rows:
        return F.scaled_dot_product_attention(q, k, v, attn_mask=attn_mask, dropout_p=dropout_p,
                                              is_causal=is_causal, **kwargs)
    return torch.cat(
        [F.scaled_dot_product_attention(part, k, v, dropout_p=dropout_p, **kwargs) for part in q.split(rows, dim=-2)],
        dim=-2,
    )
"""
    open(path, "w").write(src)
    print("argos-setup: 3D painting attention now runs in chunks")
PY

fetch() { # url dest
  if ! [ -s "$2" ]; then
    echo "argos-setup: downloading $(basename "$2")"
    curl -fL --retry 3 -o "$2.part" "$1" && mv "$2.part" "$2"
  fi
}
if [ "${COMFY_FETCH_MODELS:-0}" = "1" ]; then
  fetch https://huggingface.co/Comfy-Org/BiRefNet/resolve/main/background_removal/birefnet.safetensors \
    "$DATA/models/background_removal/birefnet.safetensors"
  fetch https://huggingface.co/nerijs/pixel-art-xl/resolve/main/pixel-art-xl.safetensors \
    "$DATA/models/loras/pixel-art-xl.safetensors"
fi
if ! ls "$DATA/models/checkpoints/"*.safetensors >/dev/null 2>&1; then
  echo "argos-setup: no SDXL checkpoint yet: put one (e.g. sd_xl_base_1.0.safetensors) in models/checkpoints"
fi

exec /comfyui/entrypoint.sh "$@"
