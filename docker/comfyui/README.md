# ComfyUI for Argos (MI50 / gfx906)

ComfyUI in one container, used by Argos's image and 3D models through
`argos-comfy` (shipped in the Argos image). Setup and the Argos config:
[docs/kb/guides/model-runtime/comfyui-images-and-3d.md](../../docs/kb/guides/model-runtime/comfyui-images-and-3d.md).

## Start it

```bash
# the render group id is different on every host
echo "RENDER_GID=$(stat -c %g /dev/dri/renderD128)" > docker/comfyui/.env
echo "COMFY_DATA=/mnt/user/appdata/comfyui" >> docker/comfyui/.env
echo "COMFY_GPUS=1" >> docker/comfyui/.env      # which MI50 (rocm-smi number)
docker compose -f docker/comfyui/docker-compose.yml up -d
docker logs -f comfyui
```

The first start installs ComfyUI-3D-rocm (pinned commit, in
`argos-setup.sh`) into `${COMFY_DATA}/custom_nodes`, its Python packages into
`${COMFY_DATA}/venv`, and with `COMFY_FETCH_MODELS=1` downloads birefnet
(background removal) and the pixel-art-xl LoRA.

Put an SDXL checkpoint in `${COMFY_DATA}/models/checkpoints` yourself (the
workflows default to `sd_xl_base_1.0.safetensors`; any SDXL or Illustrious
model works with `vars.checkpoint`). The 3D models (TripoSG 7.5 GB,
Hunyuan3D-2.1 Paint 11 GB) download on the first 3D request.

## Check it

From the Argos container:

```bash
argos-comfy check --comfy http://comfyui:8188 --workflows /app/comfy-workflows
```

It lists every workflow and any node ComfyUI is missing.

## Notes

- `--disable-dynamic-vram` is required on gfx906 with ROCm 7.14+ (the image's
  README says so).
- `seccomp=unconfined` and `shm_size: 8g` are what PyTorch on ROCm usually
  needs in a container.
- The 3D nodes are tested by their author on RDNA3 (RX 7800 XT, W7900), not
  on gfx906. Expect to find out on the first run.
- The image tag is pinned (`v0.48.0-rocm-10.1`, ComfyUI 0.48, which is what
  the workflows were checked against). Bump it on purpose and run `check`.
