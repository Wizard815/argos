---
title: Apps that plan around the scheduler
summary: Let an app see what is loaded, which app is using each model and what waits, ask for low or high priority per request, and load, unload or keep models with its own key.
category: guides
tags: [scheduler, apps, priority, status, running, unload, keep, pin, hold, queue, callers, api-keys, titan, faith]
config_keys: [routing, apiKeys]
updated: 2026-12-06
---

# Apps that plan around the scheduler

Argos decides which model loads and who waits. An app can help: look before
it calls, say when its request can wait, and (if you trust it) load or keep
models itself. All of it goes through Argos's port with the app's API key.

## Look: one call

`GET /api/schedule/status` (`?minutes=10` for how far back `recent` looks):

```json
{"connected": true, "serving": true, "pool": true,
 "models": [{"id": "chat", "state": "ready", "kept": true, "busy": 1,
             "apps": ["FAITH"], "recently_used": true, "load_seconds": 41}],
 "requests": [{"id": "7", "model": "chat", "app": "FAITH", "key": "family",
               "priority": "", "seconds": 2.5, "held": ""}],
 "queue": [{"model": "coder", "position": 1, "waited_seconds": 0.9}],
 "loading": [{"model": "coder", "unloading": ["big"], "waiting": 1, "seconds": 3}],
 "recent": [{"who": "titan", "model": "chat", "calls": 12, "last_at": 1765065000, "refused": 0}]}
```

`apps` is the app name Argos made out (an `X-Argos-App` header, a LiteLLM
alias), else the key's name. `recent` comes from the caller log. `queue`,
`loading`, `kept` and `recently_used` need the VRAM pool (Schedule on);
without it `models` comes from `/running`.

The llama-swap paths still work: `GET /running`, `GET /unload`. So do
`GET /api/pool`, `GET /api/inflight` and `GET /api/callers`.

## Say how a request should wait

Send a header with the model request:

| Header | Effect |
| --- | --- |
| `X-Argos-Priority: low` | Never unloads a model for this request. A loaded model with room serves it at once; otherwise it waits until loading its model unloads nothing. Any caller may send it. |
| `X-Argos-Priority: high` | Does not wait for a model that is only staying loaded because it was used a moment ago (the same as **Go next**). Only a key with scheduler access `control`. Others have it dropped. |
| `X-Argos-Intent: batch` | Treated as low when no priority is sent. |

Neither changes the order of requests for the same model. A low request can
wait a long time: give the client a timeout.

## Act

Needs scheduler access `control`:

- `POST /api/schedule/live/<model>/load`, `.../unload`
- `POST /api/schedule/live/<model>/keep` with `{"on": true}`: never evicted
  (pinned) until `{"on": false}`. This saves the plan, so it lasts.
- `POST /api/inflight/<id>/hold`, `DELETE .../hold`, `POST .../next`,
  `POST /api/inflight/<id>/cancel`

## Scheduler access on a key

Settings -> Security -> a key -> **Scheduler access**:

- `read` (default): GET only outside the model API: status, `/running`,
  callers, the pool. Not `GET /unload`, which changes things.
- `control`: also the actions above: load, unload, keep, holds, the loop
  guard's stop and allow, the serving switch, `PUT /api/profiles/active`
  (pick a saved profile), Images, and `X-Argos-Priority: high`.
- `none`: the model API only.

No key changes anything else. Profiles, settings, checklists, downloads,
training, launches, runners, servers, Settings -> Security, Providers and MCP
servers can run a command in Argos or send a stored token to another host, so
they need a logged-in browser. A key that tries gets `403` with "log in to
Argos".

## What goes wrong

- **403 "may only read Argos's state"**: the key is `read`; set it to
  `control` for an app that loads, unloads or keeps models.
- **401 "log in to Argos first"**: no key was sent, and the page has a
  password. Send `Authorization: Bearer <key>`.
- **No password set:** the page and these paths are open to anyone who can
  reach the port, key or not. Scheduler access only limits keys once a
  password is set.
- **`high` seems ignored:** the key is not `control`, or the request was
  sent with no key.
- **`queue` is always empty:** the VRAM pool is off (Schedule -> plan).
