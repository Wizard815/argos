---
title: API keys, access control, and keeping secrets out of your config
summary: The engine's apiKeys are all equal; per-key models, limits and MCP access are Settings -> Security keys. Use env macros for secrets.
category: guides
tags: [security, api-keys, auth, secrets, env, rate-limit, users, permissions, access-control, csrf, cross-site, bind]
config_keys: [apiKeys, macros, models.*.env]
updated: 2026-12-12
---

# API keys and keeping secrets out of your config

## Requiring a key

By default Argos is unauthenticated. Add `apiKeys` and every request needs
one:

```yaml
apiKeys:
  - "sk-hunter2"
```

Clients may present it as `Authorization: Bearer <key>`, `x-api-key: <key>`, or
HTTP Basic. The web UI and everything under `/api/` are covered too.

Generate a real one:

```console
$ printf "sk-%s\n" "$(head -c 48 /dev/urandom | base64)"
```

Multiple keys are allowed, which is how you rotate without downtime: add the
new key, move clients over, remove the old one.

All `apiKeys` are equivalent. For keys with their own model list, MCP servers,
expiry and limits (requests or tokens a minute, requests at once, tokens a day
or month), make them in Settings -> Security instead: see "Keys, MCP gateway
and cloud fallback". Those are checked on Argos's public port, so LiteLLM is
no longer needed in front for that.

**`apiKeys` is not a substitute for a firewall.** Argos starts processes
on your machine. Do not expose it to the internet on the strength of a bearer
token alone.

## Other web sites cannot drive your browser's Argos

A browser keeps your login (the session cookie, or Basic credentials typed into
its prompt) and sends it with requests that any other page starts: an image
tag, a form post. With no password set, nothing is needed at all. Argos
therefore refuses (403 "another web site started this request") a request the
browser marks as started by another site, or one whose `Origin` is not the host
it was sent to, when it changes something or is not a page being opened. This
also covers another app on another port of the same server, which counts as
the same site for cookies. The model API is left to its key rules, except
Basic credentials, which the engine refuses cross-site too (llama-swap
GHSA-g4gp-qf3f-4x4w).

Not affected: apps and scripts (they are not browsers), and any request with
`Authorization: Bearer` or `x-api-key`, which another page cannot add.

**What goes wrong:** a reverse proxy that rewrites `Host` and does not send
`X-Forwarded-Host`, used from a browser without Fetch Metadata, gets the 403 on
every change. Have the proxy keep `Host` or set `X-Forwarded-Host`.

## What a key may never do

Whatever its scheduler access, a Settings -> Security key cannot change
launches (their command lines), `/api/command/*`, runners, SSH servers, MCP
servers, providers or Security: those need a logged-in browser. A key with
`control` still loads, unloads and keeps models (see "Apps and the
scheduler"). A script that used a key to start launches gets 403 "an API key
may not change launches".

## Only listen where you need to

The one port listens on every interface by default. In `.env`:

```sh
ARGOS_BIND=127.0.0.1   # this host only: a reverse proxy or Tailscale in front
# or one LAN address: ARGOS_BIND=192.168.1.10
```

Then `docker compose up -d`. Apps on the `ai_net` Docker network still reach
`http://argos:8080/v1`, since that does not go through the published port.

## Keep the keys out of the file

Use env macros so the config itself is safe to commit:

```yaml
apiKeys:
  - "${env.ARGOS_KEY}"
  - "${env.ARGOS_KEY_ROTATE}"
```

`${env.VAR}` is substituted before anything else. **If the variable is not set,
config loading fails with an error** — which is what you want. A typo becomes a
startup failure rather than an instance running with an empty key list.

The same applies anywhere a secret appears:

```yaml
models:
  hf-model:
    env:
      - "HF_TOKEN=${env.HF_TOKEN}"
    cmd: llama-server --port ${PORT} -hf some/repo
```

## What ends up in your config file

Worth being aware of, because config files get pasted into issues and chats:

- `apiKeys` — literal keys, unless you used env macros
- `models.*.env` — literal `NAME=value` pairs
- `models.*.cmd` / `cmdStop` — full command lines, which often carry
  `--api-key` flags and absolute paths
- `macros` — **after** env substitution has already run

That last one is the non-obvious one: a macro like
`llama: "llama-server --api-key ${env.KEY}"` holds the resolved secret once the
config is loaded.

Before sharing a config, strip those. Redact rather than delete so the shape of
the problem survives.

## Related

- `reference/config/apiKeys`
- `guides/configuration/macros` — how env macros resolve
