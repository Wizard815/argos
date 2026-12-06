---
title: Serving switch, endpoint switches and the caller log
summary: Stop Argos answering model requests from the sidebar without stopping the container, switch off single endpoints or machines, and see every machine that calls for models.
category: guides
tags: [serving, pause, kill switch, stop, callers, clients, block, endpoints, log, who, machines]
config_keys: []
updated: 2026-12-06
---

# Serving switch and callers

## Stop serving without stopping the container

The switch at the top of the sidebar turns model serving off. While it is
off, every model request on Argos's port gets this answer instead of a
model's:

```json
{"error": {"code": "argos_paused", "type": "invalid_request_error",
  "message": "Argos is not serving models right now: model serving is switched off in Argos ..."}}
```

with status 503. Nothing reaches a model. Requests already running finish.
Switching off can also unload every loaded model, to free the GPUs. The
page, its API, `/v1/models` and GPU node heartbeats keep working. The switch
is kept in Argos's database, so it stays off across a restart.

API: `PUT /api/serving` with `{"on": false, "unload": true}`; `GET
/api/serving` reads it.

## Switch off one endpoint or one machine

**Callers -> Endpoints** switches off groups of model paths: chat, the
Responses and Anthropic formats, text completions, embeddings, rerank,
speech to text, text to speech, images and `/upstream/<model>`. A request
to one that is off gets 503 `endpoint_off`.

**Callers -> Machines -> Block** refuses every model request from one
address with 403 `caller_blocked`. Other machines keep working.

GPU nodes are switched off on **Servers -> GPU nodes** (see the GPU nodes
guide): the pool stops placing models there.

## The caller log

**Callers** lists every machine that asked for a model, grouped by address,
with the models it asked for, its API keys and app names, how many
requests and when it last called. Give an address a name ("Den PC") to
spot it later. **Requests** shows the newest requests one by one: when,
which machine, model, endpoint, key, app, User-Agent and the result. A
refused request shows why (serving off, endpoint off, machine blocked,
wrong key). The newest 20,000 are kept.

API: `GET /api/callers?days=7&limit=200&addr=<ip>&model=<id>`.

An app's key reads this with scheduler access `read` (the default). For a
live "who is using which model right now" in one call, see the guide on
apps that plan around the scheduler (`GET /api/schedule/status`).

## What goes wrong

- **Every app shares one address:** they call through a proxy (LiteLLM,
  Traefik) or the Docker network gateway. Give each app its own API key or
  an `X-Argos-App` header; the log shows both.
- **Argos's own Assistant still answers:** the switches are for requests
  on Argos's port. The Assistant, temperature tests and benchmarks talk to
  the engine inside the container.
- **The switch looks on in one tab and off in another:** the sidebar reads
  it every 10 seconds.
