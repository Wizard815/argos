# argos-blender: Blender for Argos's Images -> From a drawing, in a container of
# its own. Build from the repo root:
#   docker build -f docker/blender/Dockerfile -t argos-blender .
# CPU only (Mesa llvmpipe): Blender's GPU paths don't support the MI50 (gfx906),
# and a model takes about a second on the CPU anyway.
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/argos-blender ./cmd/argos-blender

FROM ubuntu:24.04
ARG BLENDER_VERSION=4.5.17
ARG BLENDER_SHA256=b7d09d1aa7c346fed1e56390e815dbf1589d47324734fbad9e2007fe75ca0b8d
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
      libegl1 libgl1 libgl1-mesa-dri libglx-mesa0 libxkbcommon0 libxi6 \
      libxrender1 libxxf86vm1 libxfixes3 libsm6 libx11-6 libxext6 \
 && curl -fsSL -o /tmp/blender.tar.xz \
      "https://download.blender.org/release/Blender${BLENDER_VERSION%.*}/blender-${BLENDER_VERSION}-linux-x64.tar.xz" \
 && echo "${BLENDER_SHA256}  /tmp/blender.tar.xz" | sha256sum -c - \
 && mkdir /opt/blender && tar -xJf /tmp/blender.tar.xz -C /opt/blender --strip-components=1 \
 && rm /tmp/blender.tar.xz \
 && apt-get purge -y curl && apt-get autoremove -y && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/argos-blender /usr/local/bin/argos-blender
USER ubuntu
ENV ARGOS_BLENDER=/opt/blender/blender ARGOS_BLENDER_LISTEN=:8161 HOME=/home/ubuntu
EXPOSE 8161
ENTRYPOINT ["/usr/local/bin/argos-blender"]
