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

| Name | On the page | Makes |
|---|---|---|
| `img-sdxl` | Picture | a picture from any SDXL checkpoint |
| `img-pixel` | Pixel art | pixel art: SDXL + the pixel-art-xl LoRA, snapped to a 1/8 grid |
| `img-pixel-photo` | Pixel art from a photo | pixel art of a photo (send it to `/v1/images/edits`) |
| `mesh-image` | 3D from a picture | a picture of one object -> textured GLB (TripoSG + Hunyuan3D-2.1 Paint) |
| `mesh-dnd` | 3D figure | text -> DnD-style character picture -> textured GLB |
| `mesh-dnd-gray` | 3D figure (no paint) | the same without paint: faster, for blockouts and 3D printing |

The 3D models have no rig (no bones). Open the GLB in Blender to rig, sculpt
or repaint it.

Every value a template has a default for can be changed per request under
`vars`, for example a different checkpoint, chunkier pixels or a smaller mesh:

```json
{"model": "img-pixel", "prompt": "a dwarf cleric", "n": 4, "size": "1024x1024",
 "vars": {"checkpoint": "illustrious.safetensors", "downscale": 0.0625, "upscale": 16}}
```

`n` runs the workflow up to 16 times with seeds counting up from `seed`, so
a set of candidates can be compared and one remade from its seed later.

## The Images page

**Images** in the Argos sidebar (between Playground and Benchmarks) is the everyday way in. It lists every workflow
Argos can route (a model whose `cmd` runs `argos-comfy`, by its aliases),
and shows only that workflow's settings. Checkpoints, LoRAs, samplers and
other lists come from ComfyUI itself, so a new model file shows up without
editing anything.

The page starts simple: pick what to make, write it, choose how many, press
**Make**. A line at the top says whether Argos reaches ComfyUI. When it
doesn't, it names the address Argos tried (start the `comfyui` container, or
fix `--comfy` / `COMFYUI_URL`). **Open ComfyUI** opens ComfyUI's own page for
building workflows; by default it is this page's host on port 8188, and you
can change it under **More options** (kept in the browser). Everything below
is under **More options**.

- **Kind** shows each template's `"label"` ("Pixel art"); the id is only a
  fallback.
- **Starters** add common phrases to the prompt ("One figure, white
  background", "Tabletop mini"). **My presets** keep a whole setup (kind,
  prompt, add-ons, size, how many, extra settings): name it and press **Save
  as preset**, or press **Save these settings as a preset** on a result.
  Presets live in the browser.
- **Add-ons** are toggles for style, art reference, point of view, lighting
  and mood (one per row, plus your own). They are added to the prompt when
  you press Make; the line under them shows what is sent.
- **Assistant**: write a rough idea or what to change ("make him older, blue
  cloak") and the Assistant rewrites the prompt with the chat model set in
  **Settings → Assistant** (`POST /api/images/assist` on the builder). In the
  viewer, **Use my note to make a new one** does the same with the note and
  makes a new batch. If the Assistant has no model yet, it says so.
- **Memory**: every gallery result is a record in the Assistant's memory
  (source `image`: name, workflow, stars, note, prompt), embedded like the
  rest. **Fix my prompt** searches it for past results like this one and
  hands the chat model the ones you rated 4-5 stars (lean toward) and 1-2
  stars (avoid). In the Assistant chat, questions about pictures ("which did
  I like?", "what went wrong with the low ones?") are answered from your own
  stars and notes. A small chat model can mix notes up; the bigger
  escalation model does this well.
- **Your pictures** holds inputs for workflows that take a picture. Add
  several at once, or **Add to my pictures** from the gallery. They are kept
  in the gallery (kind "Your pictures") and stay in the tray, even after a
  reload, until a **Make** uses them; Make runs each in turn.
- **Make** runs up to 16 at once; each result keeps its seed and gets a name
  from the prompt ("Dwarf cleric"), which you can change in the viewer.
- Open a result and press **1 to 5** to rate it and go to the next one, **0**
  to clear, arrows to move. Notes save when you leave the box.
- **Make again** repeats one result from its seed; **More like it** keeps the
  settings with new seeds; **Copy settings to the form** loads them so you
  can change one thing. Your own uploaded pictures don't have these.
- **Turn into 3D** sends a picture to a mesh workflow that takes one;
  **Redo as pixel art** puts it in Your pictures with `img-pixel-photo`.
  3D results open in a viewer (drag to turn).
- **Select** picks several results (or all shown) to rate, download as one
  zip, add to Your pictures, or delete.
- **Clean-up** deletes the files of results rated 1 (or 1-2, up to 1-4) stars
  after N days. The JSON stays, marked `pruned`, as a "not this" example for
  training; unrated results are never touched. It runs at most once an hour
  while the page is used, or now with **Clean up N now**. Settings live in
  `settings.json` in the gallery folder.
- Everything is kept in `imageGalleryDir` (default: an `images` folder next
  to `ARGOS_DB`, `/data/images` in the container): one PNG or GLB per result
  and a JSON file with the workflow, prompt, seed, changed settings and stars.
  The stars are there to train on later.

The page calls `/api/images/*`, which runs the request through Argos's own
`/v1` routes with your key, so it shows in Activity like any app.

## stable-diffusion.cpp models on the Images page

A model whose `cmd` runs `sd-server` (local or over SSH, as Engines ->
Others -> stable-diffusion.cpp writes it) shows up as a picture kind next to
the ComfyUI ones, named by its `name`. Steps and CFG start at the `--steps`
and `--cfg-scale` in its cmd and can be changed under **More options**.
sd-server only reads prompt, n and size as fields, so Argos sends negative
prompt, seed, steps and CFG in the prompt's `<sd_cpp_extra_args>` block. It
makes pictures from words only; use a ComfyUI kind to start from a picture.
Saved pictures count as AI in the gallery, like ComfyUI's.

## Text to 3D with LLaMA-Mesh

LLaMA-Mesh is a Llama 3.1 8B chat model that writes a mesh as OBJ text
(GGUF: `bartowski/LLaMA-Mesh-GGUF`). Run it as a normal llama.cpp profile
with `-c 8192` or more. Any model with `llama-mesh` in its id, `name` or
`cmd` (the GGUF file name counts) shows up under 3D on the Images page.

Argos asks it "Create a 3D model of <your words>" through `/v1/chat/completions`,
reads the `v` and `f` lines, and saves a grey, flat-shaded GLB scaled to one
unit, with a preview picture. Defaults: temperature 0.9, 4096 tokens (More
options). What goes wrong: the shapes are simple and low-poly; an answer
that runs out of tokens is cut off mid-mesh (raise `max_tokens`); an
answer with no faces fails with "no OBJ faces". It counts as AI in the
gallery.

## Your own workflows

1. Build it in ComfyUI (`http://<unraid-ip>:8188`) and use **Export (API)**.
2. Put the exported JSON under `"workflow"` in a file named after the model,
   and replace inputs with placeholders: `"{{prompt}}"`, `"{{negative}}"`,
   `"{{seed}}"`, `"{{width}}"`, `"{{height}}"`, `"{{steps}}"`, `"{{cfg}}"`,
   `"{{image}}"` (the uploaded picture's name for a LoadImage node), or any
   name you give a default.
3. Set `"kind"` (`image` or `mesh`), `"label"` (the name on the page) and `"output_node"` (the Save node whose
   files go back).
4. Copy the shipped folder to `/data/comfy/workflows`, add the file, point
   `--workflows` there and add the name to `aliases`.
5. Run `argos-comfy check --comfy http://comfyui:8188 --workflows /data/comfy/workflows`
   inside the Argos container: it lists any node class ComfyUI lacks.

Callers can only send values. A request can never carry a workflow of its
own, because ComfyUI custom nodes run Python.

## What goes wrong

- **3D painting runs out of VRAM (`Tried to allocate 33.75 GiB`)**: the
  multiview attention is too big for one piece on a card without
  memory-efficient attention. `argos-setup.sh` patches the 3D node to do it in
  1024-row pieces (`ARGOS_SDPA_CHUNK`, smaller = less VRAM, slower); restart
  `comfyui`. After bumping the node's pinned commit, check the log says the
  attention patch applied.
- **3D fails at painting with `libGL.so.1: cannot open shared object file`**:
  the image lacks the GL libraries. `argos-setup.sh` installs them on start;
  restart `comfyui` (it needs to reach the Ubuntu/Debian package mirrors).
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
