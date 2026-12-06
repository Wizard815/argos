---
title: What apps see in the model list, and calling classifiers
summary: Apps see your profiles by their own names, not base models; grouping them by server and family as folders; showing a base model anyway; calling a decision model at /v1/systemone.
category: guides
tags: [models, v1-models, profiles, aliases, groups, folders, servers, classifier, decision, systemone, openjev]
config_keys: [modelTogglesFile]
updated: 2026-12-04
---

# What apps see in the model list

Argos finds every GGUF in the models folder (the **base models**). Apps such
as Hermes, Codex or your own code only see the models you **made**: the
profiles. A request that comes in through Argos's port (the builder adds
`X-Forwarded-For`) gets this list:

| model | listed for apps | an app may call it |
| --- | --- | --- |
| a profile | yes, by its **label** | yes, by its label or its full id |
| a base model | no | only if it has a default profile (the call runs that) |
| a base model shown by hand | yes | yes |
| a model written by hand in `config.yaml` | yes | yes |

A profile's full id is `<base model>--<label>`, for example:

```text
qwen3.8-27b-turbofcfusion-735-882-here-uncen-neo-coder-max-mtp-q8_0--qwen3.8-27b-uncen-mtp-2chat-512k
```

Apps see it as `qwen3.8-27b-uncen-mtp-2chat-512k`. If two base models have a
profile with the same label (`fast`), both keep their full ids, so neither
name is ambiguous.

## Changing what apps see

Models -> Library -> **What apps see** has two choices, saved in
`modelTogglesFile`:

| choice | options |
| --- | --- |
| names | **profiles by their own name** (`qwen3.8-27b-uncen-mtp-2chat-512k`), or **model--profile** (the full id) |
| models | **only profiles** (default), **profiles, plus models with no profile** (a model you have not made a profile for yet shows under its own name), or **profiles and every model** |

Either name works when an app calls a profile, so switching names does not
break an app that saved the other one. A proxy in front of Argos such as
LiteLLM keeps its copy of the list for a few minutes: restart it to see a
change at once.

## Grouped by server and family

OpenAI's `/v1/models` is a flat list. Each row has `id`, `object`, `created`
and `owned_by`, and the spec has no field for folders, so apps cannot show
"llamacpp-rocm → gemma → my profile" from it on their own. Argos gives the
grouping two ways:

- Every row carries `meta.argos.server` (llamacpp-rocm, llamacpp-cuda,
  bonsai-rocm, vllm...), `meta.argos.family` (qwen, gemma...) and
  `meta.argos.group` (`server/family`). A profile also carries
  `meta.argos.base_model` and `meta.argos.profile`, and its `name` is the
  profile's own name. The list is sorted by server, family, then name, with
  cloud providers last. `owned_by` is the family.
- The names carry the grouping, because pickers group by the parts before
  a `/`. Models → Library → What apps see has four choices:

| choice | a profile is listed as |
| --- | --- |
| folders (default) | `llamacpp-rocm/gemma/chat` |
| folders with the model | `llamacpp-rocm/gemma/gemma-4-e4b/chat` |
| family/ in front | `gemma/chat` (Open WebUI, Cline, LiteLLM group by the first part) |
| plain names | `chat` |

With folders, Odysseus shows server and family as folders and the profile's
name as the row, and Hermes Studio shows `llamacpp-rocm › gemma` above the
profiles. Only when two profiles in one folder share a name does the model
get a folder of its own (`llamacpp-rocm/gemma/gemma-4-31b/chat`), so neither
name is ambiguous. A model with no profile is `server/family/model`. Every
older name keeps working: Argos turns the folder name back into the profile
before the engine sees the request, also right after a restart.

The server is read from the model's command:

| command starts with | server |
| --- | --- |
| `docker-llama rocm` / `remote-llama cuda` | `llamacpp-rocm` / `llamacpp-cuda` |
| `remote-llama rocm_srv3` (a server on Servers) | `llamacpp-rocm-<its name>` |
| `llama-server` | `llamacpp-local` (or `llamacpp-rocm` when its path says rocm) |
| a path with `bonsai` in it | `bonsai-rocm` (`bonsai` with no GPU in the path) |
| anything else | its program name (`vllm`, `sglang`, `whisper`...) |

Rename any of them under **server names** next to the choice, for example
`llamacpp-custom` → `bonsai-rocm`. `?all=1` is the engine's own list,
unsorted and unchanged.

## Showing a base model anyway

Models → a model's ⋯ → **Show the base model to apps**. It is listed under its
own id and can be called. It is saved in `modelTogglesFile` with the GPU
modes, so it survives a restart. **Hide the base model from apps** undoes it.

## What goes wrong

- **An app says "model … is a base model: make a profile for it".** Make a
  profile (Models → Prefab → save), give it a default, or show the base model.
- **An old app setting still uses the long id.** It keeps working; the label
  is only an extra name.
- **Apps see base models and `model--profile` names.** What apps see is set
  to show every model or full names, or the base models were shown by hand
  (⋯ menu). With plain names, a profile label that two models share keeps
  its full id; the folder names avoid that.
- **A GPU node does not get a folder of its own.** The pool picks a node when
  the model loads, so the list cannot know it ahead of time.
- **The engine's own page or the builder shows everything.** That is
  expected: they ask from inside the container (or with `?all=1`).

# Classifiers (decision models)

llama.cpp's decision models (Julia-1, Laya, Kev, lev, OpenJev, Clef) answer
questions about a text: pick one option, give a score, or yes/no. Argos finds
them by the `<arch>.decision.type` key in the GGUF and lists them under the
kind **Classifier**. They need no special flags; llama-server sets them up
from the file. Make a profile for one like for any model, then call it with
the profile's name in `model`:

```bash
curl http://argos:8080/v1/systemone -H 'Content-Type: application/json' -d '{
  "model": "openjev-router",
  "state": "I was charged twice for my order",
  "questions": {
    "team": {"type": "choice", "instructions": "Which team should handle this?",
             "criteria": {"billing": "payments, refunds, charges", "shipping": "delivery, tracking"}}
  }
}'
```

The answer has `answers.team.choice`, its `probabilities` and `confidence`.
Without `model` the call cannot be routed: Argos hosts many models, so it
always needs one. Option descriptions (as in `criteria` above) answer much
better than bare labels.
