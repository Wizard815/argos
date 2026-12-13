# argos-convert: Hugging Face safetensors models and LoRAs to GGUF, beside Argos.
#
# Built from Wizard's llama.cpp fork (mx-llama.cpp-Rocm10) at a pinned commit, so the converter scripts and
# llama-quantize are the same llama.cpp as the llama-server that runs the files. CPU only: converting and
# quantizing need no GPU.
#
#   docker compose -f docker/convert/docker-compose.yml up -d --build
#
# Bump LLAMA_REF when you rebuild llama-server from a newer fork commit.
ARG LLAMA_REPO=https://github.com/Wizard815/mx-llama.cpp-Rocm10.git
ARG LLAMA_REF=871cd6b797b2929e72e91b6f3134dfa5e1147fa6

FROM debian:bookworm-slim AS build
ARG LLAMA_REPO
ARG LLAMA_REF
RUN apt-get update && apt-get install -y --no-install-recommends build-essential cmake git ca-certificates \
    && rm -rf /var/lib/apt/lists/*
RUN git clone --filter=blob:none "$LLAMA_REPO" /src && git -C /src checkout "$LLAMA_REF"
RUN cmake -S /src -B /src/build -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=OFF -DBUILD_SHARED_LIBS=OFF \
      -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF -DLLAMA_BUILD_SERVER=OFF \
    && cmake --build /src/build --target llama-quantize -j"$(nproc)"

FROM python:3.12.12-slim-bookworm
ARG LLAMA_REF
COPY --from=build /src/build/bin/llama-quantize /usr/local/bin/llama-quantize
COPY --from=build /src/convert_hf_to_gguf.py /src/convert_lora_to_gguf.py /opt/llama.cpp/
COPY --from=build /src/conversion /opt/llama.cpp/conversion
COPY --from=build /src/gguf-py /opt/llama.cpp/gguf-py
COPY --from=build /src/requirements /opt/llama.cpp/requirements
# the fork pins these (torch CPU wheels, transformers, sentencepiece, protobuf)
RUN pip install --no-cache-dir -r /opt/llama.cpp/requirements/requirements-convert_hf_to_gguf.txt \
    && pip install --no-cache-dir /opt/llama.cpp/gguf-py
COPY argos_convert.py /app/argos_convert.py
ENV LLAMA_CPP_DIR=/opt/llama.cpp LLAMA_CPP_REF=${LLAMA_REF} CONVERT_MODELS_DIR=/app/models PORT=8190 \
    HF_HUB_DISABLE_TELEMETRY=1 HF_HOME=/tmp/hf PYTHONUNBUFFERED=1 HOME=/tmp
EXPOSE 8190
HEALTHCHECK --interval=60s --timeout=5s CMD python -c "import socket; socket.create_connection(('127.0.0.1', 8190), 3)"
CMD ["python", "-I", "/app/argos_convert.py"]
