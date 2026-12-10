# argos-node for an NVIDIA card (Tesla P4, T400) next to the MI50s.
#
# The official server-cuda image has no ggml-rpc-server, so this builds
# llama.cpp itself: CUDA + RPC, for Pascal (P4, sm_61) and Turing (T400,
# sm_75) by default. CUDA 12.8 still builds for Pascal; CUDA 13 does not.
#
#   docker compose -f docker/node/compose.cuda.yaml --env-file docker/node/.env.cuda up -d --build
#
# Build from the root of the Argos repository (it needs the Go module).
ARG CUDA_VERSION=12.8.1
ARG UBUNTU_VERSION=24.04

FROM golang:1.27-bookworm AS node
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/argos-node ./cmd/argos-node
COPY internal ./internal
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /argos-node ./cmd/argos-node

FROM docker.io/nvidia/cuda:${CUDA_VERSION}-devel-ubuntu${UBUNTU_VERSION} AS llama
# a llama.cpp release at least two weeks old; bump it on purpose
ARG LLAMA_REF=b12810
ARG CUDA_ARCHS="61;75"
RUN apt-get update && apt-get install -y --no-install-recommends git cmake build-essential libgomp1 ca-certificates \
    && rm -rf /var/lib/apt/lists/*
RUN git clone --depth 1 --branch ${LLAMA_REF} https://github.com/ggml-org/llama.cpp /llama
WORKDIR /llama
RUN cmake -B build -DGGML_NATIVE=OFF -DGGML_CUDA=ON -DGGML_RPC=ON \
      -DCMAKE_CUDA_ARCHITECTURES="${CUDA_ARCHS}" -DLLAMA_BUILD_TESTS=OFF -DLLAMA_CURL=OFF \
      -DCMAKE_EXE_LINKER_FLAGS=-Wl,--allow-shlib-undefined \
    && cmake --build build --config Release -j"$(nproc)" --target llama-server ggml-rpc-server \
    && mkdir -p /out/lib \
    && cp build/bin/llama-server build/bin/ggml-rpc-server /out/ \
    && find build -name "*.so*" -exec cp -P {} /out/lib/ \;

FROM docker.io/nvidia/cuda:${CUDA_VERSION}-runtime-ubuntu${UBUNTU_VERSION}
RUN apt-get update && apt-get install -y --no-install-recommends libgomp1 ca-certificates \
    && rm -rf /var/lib/apt/lists/*
COPY --from=llama /out/ /app/
COPY --from=node /argos-node /usr/local/bin/argos-node
ENV LD_LIBRARY_PATH=/app/lib \
    ARGOS_NODE_MODELS=/models \
    ARGOS_NODE_LISTEN=:8089 \
    ARGOS_NODE_LLAMA_SERVER=/app/llama-server \
    ARGOS_NODE_RPC_SERVER=/app/ggml-rpc-server
EXPOSE 8089
HEALTHCHECK --interval=30s --timeout=5s CMD ["/usr/local/bin/argos-node", "version"]
ENTRYPOINT ["/usr/local/bin/argos-node"]
CMD ["serve"]
