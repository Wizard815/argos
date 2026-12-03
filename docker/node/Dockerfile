# argos-node: lend this PC's GPUs to the main Argos.
#
# Built on the llama.cpp image this PC runs models with, so the node's
# llama-server is the one you already trust here. For MI50s (gfx906) use your
# own ROCm build, for example the mx-llama.cpp-Rocm10 image:
#
#   docker build -f docker/node/Dockerfile \
#     --build-arg BASE_IMAGE=ghcr.io/ggml-org/llama.cpp --build-arg BASE_TAG=server-rocm \
#     -t argos-node .
#
# Build from the root of the Argos repository (it needs the Go module).
ARG BASE_IMAGE=ghcr.io/ggml-org/llama.cpp
ARG BASE_TAG=server-rocm

FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/argos-node ./cmd/argos-node
COPY internal ./internal
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /argos-node ./cmd/argos-node

FROM ${BASE_IMAGE}:${BASE_TAG}
COPY --from=build /argos-node /usr/local/bin/argos-node
# the official llama.cpp images keep llama-server in /app
ENV ARGOS_NODE_MODELS=/models \
    ARGOS_NODE_LISTEN=:8089
EXPOSE 8089
HEALTHCHECK --interval=30s --timeout=5s CMD ["/usr/local/bin/argos-node", "version"]
ENTRYPOINT ["/usr/local/bin/argos-node"]
CMD ["serve"]
