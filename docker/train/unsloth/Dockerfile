# argos-train-unsloth: the second training node, Argos's trainer with Unsloth doing the model side.
# Built on argos-train's image (same PyTorch for gfx906, same GGUF converter), so build that one first.
#
#   docker compose -f docker/train/docker-compose.yml --profile unsloth up -d --build
#
# Unsloth is installed without its dependency list: that list would pull a CUDA xformers and could replace the
# gfx906 PyTorch. torch is pinned to what the base image has while the rest installs.
FROM argos-train:local

RUN set -eux; \
    python3 -c "import torch; print('torch==' + torch.__version__)" > /tmp/keep-torch.txt; \
    python3 -m pip install --no-cache-dir -c /tmp/keep-torch.txt \
      "trl<=1.20.0" datasets diffusers rich typer pydantic pyyaml nest-asyncio psutil tqdm packaging wheel; \
    python3 -m pip install --no-cache-dir --no-deps unsloth==2026.12.19 "unsloth_zoo>=2026.12.16"; \
    python3 -c "import torch; assert 'torch==' + torch.__version__ == open('/tmp/keep-torch.txt').read().strip()"

COPY train_unsloth.py /opt/argos-train/
ENV TRAIN_ENGINE=unsloth TRAIN_SCRIPT=train_unsloth.py HF_HUB_DISABLE_XET=1
