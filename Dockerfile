# Argos: the engine (Go) and the builder (Python) in one image.
#
# You bring the backend. setup/setup.sh picks the base for you:
#   Mode 1  llama.cpp inside Argos: Argos is built on a llama.cpp image, e.g. the official
#           ghcr.io/ggml-org/llama.cpp (BASE_TAG server-rocm or server-cuda), or your own
#   Mode 2  a llama.cpp container next to Argos per model (docker-llama): plain ubuntu
#   Mode 3  your existing llama.cpp container(s) over SSH (remote-llama): plain ubuntu
#
#   docker build --build-arg BASE_IMAGE=ghcr.io/ggml-org/llama.cpp --build-arg BASE_TAG=server-rocm -t argos .

ARG BASE_IMAGE=ubuntu
ARG BASE_TAG=24.04

# ---- engine: the UI and the Go binary, built the way the Makefile does it ----
FROM golang:1.27-bookworm AS engine
RUN curl -fsSL https://deb.nodesource.com/setup_22.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY . .
RUN make linux-amd64
# argos-node: runs a model on another PC when the pool places it there (see docker/node)
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o build/argos-node ./cmd/argos-node
# argos-comfy: serves ComfyUI workflows as image and 3D models (docker/comfyui)
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o build/argos-comfy ./cmd/argos-comfy

# ---- runtime: your llama.cpp image plus Argos ----
FROM ${BASE_IMAGE}:${BASE_TAG}

USER root
RUN command -v curl >/dev/null 2>&1 || (apt-get update \
    && apt-get install -y --no-install-recommends curl ca-certificates \
    && rm -rf /var/lib/apt/lists/*)

# the Servers view reaches other machines over SSH (ssh to connect, ssh-keygen for each server's key)
RUN command -v ssh >/dev/null 2>&1 && command -v ssh-keygen >/dev/null 2>&1 || (apt-get update \
    && apt-get install -y --no-install-recommends openssh-client \
    && rm -rf /var/lib/apt/lists/*)

# The libraries Blender needs for Images -> From a drawing (headless, Mesa on the CPU, ~60 MB). Blender itself
# (~400 MB) is installed from Engines -> Others into /data/runners/blender, so it survives rebuilds; these
# libraries are what it needs from the image. ARGOS_BLENDER_LIBS=0 leaves them out (Blender then runs in an
# argos-blender container, docker/blender).
ARG ARGOS_BLENDER_LIBS=1
RUN if [ "$ARGOS_BLENDER_LIBS" = "1" ]; then apt-get update \
    && apt-get install -y --no-install-recommends libegl1 libgl1 libgl1-mesa-dri libglx-mesa0 libxkbcommon0 \
       libxi6 libxrender1 libxxf86vm1 libxfixes3 libsm6 libx11-6 libxext6 xz-utils \
    && rm -rf /var/lib/apt/lists/*; fi

# uv brings its own Python, so the base image does not need one
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
COPY builder/requirements.txt /tmp/requirements.txt
RUN UV_PYTHON_INSTALL_DIR=/opt/python uv venv --python 3.14 /opt/venv \
    && uv pip install --python /opt/venv/bin/python -r /tmp/requirements.txt
# Inspect AI runs imported .py checklist tasks (Playground -> Checklists). Build with
# --build-arg ARGOS_INSPECT=0 to leave it out: YAML checklists work without it.
ARG ARGOS_INSPECT=1
COPY builder/requirements-inspect.txt /tmp/requirements-inspect.txt
RUN if [ "$ARGOS_INSPECT" = "1" ]; then uv pip install --python /opt/venv/bin/python -r /tmp/requirements-inspect.txt; fi
# ffmpeg for the ffmpeg add-on (uploaded m4a/mp3/ogg/webm -> the 16 kHz WAV whisper reads). Installed with the
# add-on's own Install it lives in the container and is gone after every rebuild; built in here it is not.
# docker-compose passes ARGOS_FFMPEG from .env: set ARGOS_FFMPEG=1 to build it in.
ARG ARGOS_FFMPEG=0
RUN if [ "$ARGOS_FFMPEG" = "1" ] && ! command -v ffmpeg >/dev/null 2>&1; then apt-get update \
    && apt-get install -y --no-install-recommends ffmpeg \
    && rm -rf /var/lib/apt/lists/*; fi

# uv brings its own Python and the base image may have none at all, so `python`
# is not on PATH by default. Put the venv's first: the app's own interpreter is
# the one anything run in here should get. /app/bin follows so the wrappers
# shipped with the image - argos-migrate, remote-llama - are found by name
# rather than having to be spelled out in full.
ENV PATH="/opt/venv/bin:/app/bin:$PATH"

COPY --from=engine /src/build/argos-linux-amd64 /app/argos
COPY --from=engine /src/build/argos-node /app/bin/argos-node
COPY --from=engine /src/build/argos-comfy /app/bin/argos-comfy
# the shipped ComfyUI workflow templates; copy them to /data/comfy/workflows to change them
COPY docker/comfyui/workflows /app/comfy-workflows
# The remote-llama and docker-llama wrappers ship in the image (/app/lib), and
# /app/bin/<name> is a small launcher that runs /app/setup/<name>.sh when the
# setup folder is mounted there, so the scripts stay editable without a rebuild.
# Mount the folder, not the single file: a single-file bind mount goes stale
# ("stale file handle") as soon as an editor, git or the mover replaces the
# file, and then no model starts until the container is recreated.
COPY setup/remote-llama.sh /app/lib/remote-llama.sh
# Mode 2: docker-llama starts a llama.cpp container per model through the host's docker.sock
COPY setup/docker-llama.sh /app/lib/docker-llama.sh
COPY docker/wrapper-launcher.sh /app/lib/wrapper-launcher.sh
COPY --from=docker:27-cli /usr/local/bin/docker /usr/local/bin/docker
RUN chmod 755 /app/lib/*.sh \
    && ln -s /app/lib/wrapper-launcher.sh /app/bin/remote-llama \
    && ln -s /app/lib/wrapper-launcher.sh /app/bin/docker-llama
# The official llama.cpp images keep llama-server in /app, which is not on PATH
RUN if ! command -v llama-server >/dev/null 2>&1 && [ -x /app/llama-server ]; then \
      ln -s /app/llama-server /usr/local/bin/llama-server; fi
COPY builder/src /app/builder/src
# The scripts that run inside the container - currently the data migration.
# builder/src alone was copied before, which meant scripts/migrate_to_postgres.py
# was not in the image and the documented command could not work.
COPY builder/scripts /app/builder/scripts
COPY setup/argos-migrate.sh /app/bin/argos-migrate
COPY setup/argos-password.sh /app/bin/argos-password
RUN chmod 755 /app/bin/argos-migrate /app/bin/argos-password
COPY docker/argos.config.yaml /app/config.yaml
COPY docker/argos-entrypoint.sh /app/argos-entrypoint.sh

ENV ARGOS_ENGINE_URL=http://127.0.0.1:8081 \
    MODELS_DIR=/app/models \
    # The engine's database. The builder is given its own file by the entrypoint
    # (ARGOS_BUILDER_DB, default /data/builder.db): two processes on one SQLite file
    # contend for its lock, and when one wins the other's reads block forever.
    ARGOS_DB=/data/argos.db \
    ARGOS_RUNS_DIR=/data/runs \
    ARGOS_ENGINE_LOG_DIR=/data/engine-logs \
    ARGOS_SCHEDULE_FILE=/app/config.d/scheduler.generated.yaml \
    HOST=0.0.0.0 \
    PORT=8080

VOLUME ["/data", "/app/config.d"]
EXPOSE 8080
WORKDIR /app
HEALTHCHECK CMD curl -f http://localhost:8080/health || exit 1
ENTRYPOINT ["/app/argos-entrypoint.sh"]
