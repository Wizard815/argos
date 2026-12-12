---
title: Images and 3D models from ComfyUI
summary: Serve ComfyUI workflows (pixel art, SDXL, text or picture to a textured GLB) as Argos models with argos-comfy, on the MI50s, and give the VRAM back when idle.
category: guides
tags: [comfyui, images, gallery, images-page, stars, image-generation, pixel-art, 3d, glb, mesh, triposg, hunyuan3d, gfx906, mi50]
config_keys: [models.*.cmd, models.*.aliases, models.*.vram, models.*.ttl, includeAliasesInList, imageGalleryDir]
updated: 2026-12-12
---

# Images and 3D models from ComfyUI

ComfyUI runs in its own container (`docker/comfyui/`). Argos does not start
it; Argos starts `argos-comfy`, a small bridge shipped in the image, as a
model's `cmd`. The bridge fills a saved workflow template with the request's
prompt, seed and size, runs it on ComfyUI and sends the result back:

| Route | Body | Answer |
|---|---|---|
| `POST /v1/images/generations` | OpenAI images JSON | `data[].b64_json` (PNG), `data[].seed` |
| `POST /v1/images/edits` | multipart: `image`, `prompt` | same as above |
| `POST /v1/meshes/generations` | JSON: `prompt` and/or `image` (base64 or data URL) | `data[].b64_data` (GLB), `mime_type`, `filename`, `seed`, `preview_b64` |

The model name picks the template: `img-pixel` runs `img-pixel.json`.

## Config

```yaml
includeAliasesInList: true
models:
  comfyui:
    name: ComfyUI (images and 3D)
    cmd: argos-comfy serve --listen :${PORT} --comfy http://comfyui:8188 --workflows /app/comfy-workflows
    checkEndpoint: /health
    ttl: 600
    vram: 14
    aliases: [img-pixel, img-pixel-photo, img-sdxl, mesh-image, mesh-dnd, mesh-dnd-gray]
    capabilities:
      in: [text, image]
      out: [image]
```

- One model with aliases, not one model per workflow: they all share one
  ComfyUI, so the pool should count its VRAM once. `vram: 14` covers the 3D
  workflows (about 10 GiB, 13 on the first run); SDXL alone is about 8.
- When Argos stops the model (ttl, a swap, Unload), the bridge asks ComfyUI
  to unload its models (`POST /free`), so the card is free for llama-server
  again. Do not set `cmdStop`: it replaces the stop signal the bridge listens
  for. `argos-comfy free` does the same by hand.
- `checkEndpoint: /health` passes only when ComfyUI answers, so a stopped
  ComfyUI shows as a failed load, not as broken images.

## Shipped workflows

| Name | Makes |
|---|---|
| `img-sdxl` | a picture from any SDXL checkpoint |
| `img-pixel` | pixel art: SDXL + the pixel-art-xl LoRA, snapped to a 1/8 grid |
| `img-pixel-photo` | pixel art of a photo (send it to `/v1/images/edits`) |
| `mesh-image` | a picture of one object -> textured GLB (TripoSG + Hunyuan3D-2.1 Paint) |
| `mesh-dnd` | text -> DnD-style character picture -> textured GLB |
| `mesh-dnd-gray` | the same without paint: faster, for blockouts and 3D printing |

Every value a template has a default for can be changed per request under
`vars`, for example a different checkpoint, chunkier pixels or a smaller mesh:

```json
{"model": "img-pixel", "prompt": "a dwarf cleric", "n": 4, "size": "1024x1024",
 "vars": {"checkpoint": "illustrious.safetensors", "downscale": 0.0625, "upscale": 16}}
```

`n` runs the workflow up to 16 times with seeds counting up from `seed`, so
a set of candidates can be compared and one remade from its seed later.

## The Images page

**Images** in the sidebar is the everyday way in. It lists every workflow
Argos can route (a model whose `cmd` runs `argos-comfy`, by its aliases),
and shows only that workflow's settings. Checkpoints, LoRAs, samplers and
other lists come from ComfyUI itself, so a new model file shows up without
editing anything.

- **Make** runs up to 16 at once; each result keeps its seed.
- Open a result and press **1 to 5** to rate it and go to the next one, **0**
  to clear, arrows to move. Notes save when you leave the box.
- **Make again** repeats one result from its seed; **More like it** keeps the
  settings with new seeds; **Use settings** loads them into the form.
- **Turn into 3D** sends a picture to a mesh workflow that takes one;
  **Use as input picture** feeds it to a photo workflow such as
  `img-pixel-photo`. 3D results open in a viewer (drag to turn).
- Everything is kept in `imageGalleryDir` (default: an `images` folder next
  to `ARGOS_DB`, `/data/images` in the container): one PNG or GLB per result
  and a JSON file with the workflow, prompt, seed, changed settings and stars.
  The stars are there to train on later.

The page calls `/api/images/*`, which runs the request through Argos's own
`/v1` routes with your key, so it shows in Activity like any app.

## Your own workflows

1. Build it in ComfyUI (`http://<unraid-ip>:8188`) and use **Export (API)**.
2. Put the exported JSON under `"workflow"` in a file named after the model,
   and replace inputs with placeholders: `"{{prompt}}"`, `"{{negative}}"`,
   `"{{seed}}"`, `"{{width}}"`, `"{{height}}"`, `"{{steps}}"`, `"{{cfg}}"`,
   `"{{image}}"` (the uploaded picture's name for a LoadImage node), or any
   name you give a default.
3. Set `"kind"` (`image` or `mesh`) and `"output_node"` (the Save node whose
   files go back).
4. Copy the shipped folder to `/data/comfy/workflows`, add the file, point
   `--workflows` there and add the name to `aliases`.
5. Run `argos-comfy check --comfy http://comfyui:8188 --workflows /data/comfy/workflows`
   inside the Argos container: it lists any node class ComfyUI lacks.

Callers can only send values. A request can never carry a workflow of its
own, because ComfyUI custom nodes run Python.

## What goes wrong

- **422 "Value not in list: ckpt_name"**: the checkpoint or LoRA file is not
  in ComfyUI's `models/` folder. Put it there or set `vars.checkpoint`.
- **422 naming a node and "HIP out of memory"**: another model holds the
  card. Raise `vram` so the pool frees room first.
- **502 "ComfyUI ... isn't answering"**: the comfyui container is stopped or
  not on `ai_net`.
- **504**: the job took longer than `--timeout` (20 minutes by default). A
  textured mesh on an MI50 can take several minutes; the first run also
  downloads about 18 GB of 3D models.
- **Missing nodes from `check`**: the 3D nodes were not installed. Look at
  `docker logs comfyui` for the argos-setup lines.
- gfx906 is untested by the 3D node authors (they test RDNA3). If TripoSG or
  the painter fails on the MI50, `mesh-dnd-gray` and the image workflows
  still work.
