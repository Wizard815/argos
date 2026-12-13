# argos-train: LoRA training for Argos's Train tab, on the MI50s (gfx906).
#
# Base: mixa3607's PyTorch build for gfx906 on ROCm 10.1, the same ROCm line as
# docker/comfyui. The GGUF converter comes from Wizard's mx-llama.cpp fork at a
# fixed commit, so a LoRA converts the way that fork loads it.
#
#   docker build -t argos-train docker/train
FROM docker.io/mixa3607/pytorch-gfx906:v2.14.1-rocm-10.1

ARG LLAMA_REPO=https://github.com/Wizard815/mx-llama.cpp-Rocm10.git
ARG LLAMA_COMMIT=871cd6b797b2929e72e91b6f3134dfa5e1147fa6

RUN set -eux; \
    git init /opt/llama.cpp; cd /opt/llama.cpp; \
    git remote add origin "$LLAMA_REPO"; \
    git fetch --depth 1 origin "$LLAMA_COMMIT"; \
    git checkout --quiet FETCH_HEAD; \
    find . -mindepth 1 -maxdepth 1 ! -name 'convert_*.py' ! -name conversion ! -name gguf-py ! -name models -exec rm -rf {} +

COPY trainer/requirements.txt /opt/argos-train/requirements.txt
RUN python3 -m pip install --no-cache-dir -r /opt/argos-train/requirements.txt /opt/llama.cpp/gguf-py

COPY trainer/ /opt/argos-train/
ENV MODELS_DIR=/models WORK_DIR=/work TRAIN_PORT=8196 \
    CONVERT_LORA=/opt/llama.cpp/convert_lora_to_gguf.py \
    HF_HOME=/work/hf-cache PYTHONUNBUFFERED=1
EXPOSE 8196
HEALTHCHECK --interval=30s --timeout=5s CMD python3 -c "import urllib.request;urllib.request.urlopen('http://127.0.0.1:8196/health')"
CMD ["python3", "/opt/argos-train/server.py"]
