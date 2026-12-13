---
title: From a drawing - rigged 3D models with Blender, no AI
summary: Images -> From a drawing turns your drawing into rigged, coloured 3D models with Blender, learns your taste from stars, and keeps Steam-safe models apart from AI ones.
category: guides
tags: [images, drawing, blender, 3d, glb, rig, steam, ai disclosure, taste, stars, argos-blender, draw]
config_keys: [imageGalleryDir]
updated: 2026-12-13
---

# From a drawing: rigged 3D models with Blender

Images has two tabs. **Make with ComfyUI** is AI. **From a drawing** is
not: Blender makes the shape, colours and bones from your drawing with fixed
algorithms (fill the outline, give it depth, paint the drawing on, bones
along centre lines). A small taste model learns from your 1-5 stars which
settings to try next; it only picks numbers, it never makes pictures or
meshes.

## Setting it up

Blender is an install, like Kokoro:

- **Inside Argos:** Engines -> Others -> Blender -> Install. It downloads
  Blender 4.5.17 LTS (about 400 MB, checked against its sha256) into
  `/data/runners/blender`, so it survives rebuilds. The image carries the GL
  libraries it needs (`ARGOS_BLENDER_LIBS=1`, the default). CPU only: about
  a second a model.
- **In its own container:** `docker compose -f docker/blender/docker-compose.yml up -d`
  starts `argos-blender` on ai_net. On the Blender card pick "a service that
  is already running", URL `http://argos-blender:8161`, and put the same
  `ARGOS_BLENDER_TOKEN` in both `.env` files. Argos sends each batch with its
  drawing and gets the models back; the worker keeps nothing.

Drawings and ratings live in `/data/draw` (`ARGOS_DRAW_DIR`). Back it up to
keep your taste.

## Using it

1. Upload a drawing: one character, front view, arms away from the body,
   closed outlines, plain paper.
2. Make a batch (6-100). Rate with 1-5 on a focused card; it jumps on.
3. More like this, lock a setting, set sliders by hand, or tweak in words
   (the Assistant's chat model, as the `assistant` model, turns words into
   numbers).
4. **Keep in gallery** copies the GLB (rigged) into the gallery marked
   **No AI**. **3D figure (AI)** puts its front picture in Your pictures with
   "3D from a picture" picked: what ComfyUI makes from it is AI.

## Steam: what is marked how

Every gallery entry has `made_by`, set by the route that saved it, never by
the caller:

| made_by | From | Disclose on Steam? |
|---|---|---|
| `blender` | Keep in gallery | No |
| `you` | your own upload | Only if it was AI before you uploaded it |
| `ai` | any ComfyUI workflow, even from a Blender picture | Yes |

Gallery -> **Steam-safe only** hides `ai`. `/api/images?steam_safe=1` does
the same for scripts. Nothing from the gallery goes back into the drawing
panel; it only takes drawings you upload.

## What goes wrong

- "Blender isn't installed": press Install on the Blender card, or set the
  worker URL. The page says which.
- Install step 1 fails outside Docker: install the GL libraries listed in
  the step with your package manager.
- Worker answers 401: `ARGOS_BLENDER_TOKEN` differs between the containers.
- Paper leaks into the shape: close the gaps in your outline.
