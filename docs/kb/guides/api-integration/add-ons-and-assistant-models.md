---
title: Add-ons and borrowing the Assistant's models
summary: Add-on apps in the sidebar with a health dot, the Assistant's models as assistant, assistant-big and assistant-embed on /v1, and pictures from drawtoasset into Images.
category: guides
tags: [add-ons, addons, sidebar, health, assistant, assistant-embed, alias, drawtoasset, benchboard, lab, live argos board, workshop, images, upload]
config_keys: []
updated: 2026-12-13
---

# Add-ons and borrowing the Assistant's models

## Add-ons in the sidebar

Settings → **Add-ons** lists apps that go along with Argos. Each one gets a
link in the sidebar, under Assistant, with a dot:

| Field | What |
|---|---|
| Name | shown in the sidebar |
| Address Argos uses | how the Argos container reaches it, e.g. `http://drawtoasset:8160` |
| Address your browser opens | only when it differs, e.g. `http://<server-ip>:8160` |
| Health path | asked with GET every minute, e.g. `/api/me` |

Any answer below 500 except 404 counts as up, so a login answer (401) is
fine. A red dot says why on hover: no answer, or the code it got. Argos asks
only the health path; it never sends an add-on anything else. One-click
suggestions: L.A.B (Live Argos Board, once called
benchboard; its container is still `benchboard`, `:9740`), Workshop (`:8175`).
A suggestion you already added under its old name or address isn't offered again. Change the addresses if your container names differ.

## The Assistant's models on /v1

Apps can send these model names to `/v1/*` instead of a real model:

| Name | Is |
|---|---|
| `assistant` | the Assistant's chat model (Settings → Assistant) |
| `assistant-big` | the bigger model hard questions go to; the chat model when none is set |
| `assistant-embed` | the memory's embedding model (Settings → Assistant → Memory) |

Argos swaps in the real name before anything else, so the request is like
any other: the key's model rules are checked against the real model, it
shows in Callers under the real model, and `X-Argos-Priority: low` still
works. The engine gets `X-Argos-Alias` with the name that was asked for.

In endpoint mode the request goes to the Assistant's endpoint (like a
provider's model), and `assistant-big` is the same model: endpoint mode
never escalates. In managed mode Argos starts the Assistant's profile first,
waiting up to two minutes. Nothing set up: `503 assistant_not_ready`, with
where to set it.

```bash
curl -s http://<argos>:8081/v1/chat/completions -H "Authorization: Bearer $ARGOS_KEY" \
  -H "X-Argos-Priority: low" -d '{"model":"assistant","messages":[{"role":"user","content":"hi"}]}'
```

## Pictures from another app into Images

The drawing panel is now built in (see the guide on Images -> From a
drawing). This route stays for other apps.

drawtoasset can send a drawing (or its render) to Images, one way only:

1. `POST /api/images/upload` with JSON `{"image": "<base64 or data URL>",
   "title": "Goblin", "from": "drawtoasset", "ref": "goblins/v12"}`.
   PNG, JPEG or WebP. `from` is an app name (letters, digits, `. _ -`, up to
   40), `ref` one line of up to 200. The answer is the gallery entry; keep
   its `id`.
2. Open `<argos>/#images?pic=<id>&kind=mesh-image` in a new tab. The picture
   goes in Your pictures and the kind is picked; the person presses Make.
   `kind` is any workflow id; leave it out to keep the current one.

A key with scheduler access `read` may make this one POST (and nothing else
that changes things); `none` may not. Results made from the picture carry
`from` and `ref`, show a "from drawtoasset" badge, and a 3D result's
details say it is AI 3D to disclose on Steam if it ships. Argos never sends
anything back to drawtoasset.
