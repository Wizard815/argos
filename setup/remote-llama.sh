#!/usr/bin/env bash
# remote-llama: make "start llama-server" mean "start it in ANOTHER container over SSH".
# The same works for any server program that takes --port or --listen-port (whisper-server, sd-server):
# <NAME>_SSH_BIN names it.
#
#   remote-llama <backend> <llama-server args...>
#   e.g. remote-llama rocm --host 0.0.0.0 --port 5801 -ngl 99 -m /app/models/x.gguf
#   remote-llama <backend> --bench <llama-bench args...>
#   runs llama-bench there instead (the Playground's llama-bench tab): no port, nothing forwarded
#   remote-llama <backend> --ps
#   lists the llama.cpp processes there with their memory and CPU time (Argos's CPU view)
#
# Argos runs this as the model's command. It:
#   * ssh's into the llama.cpp container for that backend and runs llama-server there
#   * forwards localhost:<port> here -> <port> there, so Argos's default proxy
#     (http://localhost:${PORT}) just works, for scanned and Odysseus models alike
#   * passes GPU-pinning env vars (HIP_VISIBLE_DEVICES, ...) across, since ssh drops them
#   * uses -tt so the remote llama-server gets a hangup when this process is stopped
#     (that is how Argos "unloads" it -- verify the VRAM is actually freed)
#
# Per backend NAME (rocm, cuda, custom) it reads, upper-cased:
#   <NAME>_SSH_HOST (required)  <NAME>_SSH_PORT (22)  <NAME>_SSH_USER (root)
#   <NAME>_SSH_BIN  (llama-server, path of the binary inside that container)
# The variables a model or profile sets itself (ARGOS_MODEL_ENV, from Argos) are
# passed on too, except keys, tokens and passwords, and the settings named here.
# Shared: REMOTE_SSH_KEY (/run/secrets/argos_ssh_key), REMOTE_ENV_PASSTHRU,
#         REMOTE_KNOWN_HOSTS (/data/ssh_known_hosts)
#
# REQUIREMENT: the models folder is mounted at the SAME path in both containers
# (/app/models), so ${MODEL_PATH} means the same file on both sides.
set -euo pipefail

[[ $# -ge 1 ]] || { echo "usage: remote-llama <backend> <llama-server args...>" >&2; exit 2; }
name="$1"; shift
NAME="${name^^}"

get() { local v="${NAME}_$1"; printf '%s' "${!v:-$2}"; }
if [[ "$name" == *@* ]]; then
  # Direct form, used by Servers -> Local runners set to "Other server":
  #   remote-llama user@host[:port] <program on that server> <its args...>
  # (whisper-server, sd-server, Kokoro) - no <NAME>_SSH_* variables needed.
  [[ $# -ge 1 ]] || { echo "usage: remote-llama user@host[:port] <program> <args...>" >&2; exit 2; }
  user="${name%%@*}"; host="${name#*@}"; sport=22
  if [[ "$host" == *:* ]]; then sport="${host##*:}"; host="${host%:*}"; fi
  bin="$1"
  [[ "$bin" == "--ps" ]] || shift  # remote-llama user@host --ps: the processes there, like the named form
else
  host="$(get SSH_HOST "")"
  [[ -n "$host" ]] || { echo "remote-llama: ${NAME}_SSH_HOST is not set" >&2; exit 2; }
  user="$(get SSH_USER root)"; sport="$(get SSH_PORT 22)"; bin="$(get SSH_BIN llama-server)"
fi
key="${REMOTE_SSH_KEY:-/run/secrets/argos_ssh_key}"
# Without the key ssh only says "Permission denied (publickey)", which reads like the far side's fault.
[[ -r "$key" ]] || { echo "remote-llama: no SSH key at $key. Set REMOTE_SSH_KEY_FILE in .env to the private key on the host and mount it there (docker-compose.override.yaml: \${REMOTE_SSH_KEY_FILE}:/run/secrets/argos_ssh_key:ro), then recreate the container." >&2; exit 2; }
known="${REMOTE_KNOWN_HOSTS:-/data/ssh_known_hosts}"
passthru="${REMOTE_ENV_PASSTHRU:-HIP_VISIBLE_DEVICES CUDA_VISIBLE_DEVICES ROCR_VISIBLE_DEVICES HSA_OVERRIDE_GFX_VERSION LLAMA_ENABLE_MTP_OPT}"
for v in ${ARGOS_MODEL_ENV:-}; do
  [[ "$v" =~ ^[A-Za-z_][A-Za-z0-9_]*$ && " $passthru " != *" $v "* ]] || continue
  [[ "${v^^}" =~ (^|_)(API_?KEY|APIKEY|KEY|TOKEN|SECRET|PASSWORD|PASSWD|PASS|AUTH|CREDENTIALS?)(_|$) ]] && continue
  case "$v" in PATH|HOME|ARGOS_*|REMOTE_*|*_SSH_*) continue ;; esac
  passthru+=" $v"
done

# --ps: what the model server processes there use (llama.cpp, CrispASR, whisper, sd, Kokoro), for Argos's CPU view (no tty, nothing forwarded):
# one line each, "<pid> <rss KiB> <cpu seconds so far> <command line>"
if [[ "${1:-}" == "--ps" ]]; then
  exec ssh -i "$key" -p "$sport" \
    -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$known" -o ConnectTimeout=5 \
    "${user}@${host}" "ps -eo pid=,rss=,times=,args= 2>/dev/null | grep -E '[l]lama-(server|bench)|[c]rispasr|[w]hisper-server|[s]d-server|-m [u]vicorn' || true"
fi

# llama-bench: the binary beside llama-server there (or <NAME>_SSH_BENCH_BIN), no port to forward
bench=0
if [[ "${1:-}" == "--bench" ]]; then
  bench=1; shift
  bbin="$(get SSH_BENCH_BIN "")"
  if [[ -z "$bbin" ]]; then
    if [[ "$bin" == */* ]]; then bbin="${bin%/*}/llama-bench"; else bbin="llama-bench"; fi
  fi
  bin="$bbin"
fi

# find the port llama-server will listen on
lport=""; args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
  case "${args[i]}" in
    --port|-p|--listen-port) lport="${args[i+1]:-}" ;;
    --port=*)  lport="${args[i]#--port=}" ;;
    --listen-port=*) lport="${args[i]#--listen-port=}" ;;
  esac
done
[[ $bench == 1 || "$lport" =~ ^[0-9]+$ ]] || { echo "remote-llama: no --port <n> in the llama-server args" >&2; exit 2; }

# remote command: exec env K=V... <bin> <args...>, every word shell-quoted
# CPU-only models (HIP_VISIBLE_DEVICES=-1, e.g. the CPU embedding model): llama-server
# would take a thread per core and starve everything else on the box (games, the
# other apps). Cap them at REMOTE_CPU_THREADS (8) unless the args set threads, and
# start them at nice REMOTE_CPU_NICE (10) so other work wins. (RaidLab, 2026-11-27)
cpu_only=0
if [[ "${HIP_VISIBLE_DEVICES:-}" == "-1" && $bench == 0 ]]; then
  cpu_only=1
  has_t=0
  for a in "${args[@]}"; do case "$a" in -t|--threads|--threads=*|-t*) has_t=1 ;; esac; done
  # REMOTE_CPU_THREADS=0: add no thread flags (a CPU server that is not llama.cpp, like the Kokoro uvicorn)
  [[ $has_t == 1 || "${REMOTE_CPU_THREADS:-8}" == 0 ]] || args+=(--threads "${REMOTE_CPU_THREADS:-8}" --threads-batch "${REMOTE_CPU_THREADS:-8}")
fi
if [[ $cpu_only == 1 ]]; then rcmd="exec nice -n ${REMOTE_CPU_NICE:-10} env"; else rcmd="exec env"; fi
for v in $passthru; do
  [[ -n "${!v:-}" ]] && rcmd+=" $(printf '%q' "$v=${!v}")"
done
rcmd+=" $(printf '%q' "$bin")"
for a in "${args[@]}"; do rcmd+=" $(printf '%q' "$a")"; done

# Before starting a server: a card this model will use may still hold memory that
# no running Argos model accounts for - a model that was just unloaded (above all a
# whole-machine sidecar such as Maya or Llaminar) is still giving it back. Starting
# now fails with "out of memory". So wait until that memory is released, the reading
# has been steady for REMOTE_VRAM_STEADY s (another app that keeps it, e.g. a CI job),
# or REMOTE_VRAM_WAIT s (90) have passed. Reads the engine's own /api/pool (live
# reading vs. its accounting). REMOTE_VRAM_WAIT=0 turns it off. (RaidLab, 2026-11-27)
wait_vram_release() {
  [[ "${REMOTE_VRAM_WAIT:-90}" == 0 || "${HIP_VISIBLE_DEVICES:-}" == "-1" ]] && return 0
  command -v python3 >/dev/null || return 0
  python3 - "${HIP_VISIBLE_DEVICES:-}" "${REMOTE_VRAM_WAIT:-90}" "${REMOTE_VRAM_SLACK_GIB:-2}" "${REMOTE_VRAM_STEADY:-15}" <<'PY' || true
import json, sys, time, urllib.request
vis, wait, slack, steady = sys.argv[1], float(sys.argv[2]), float(sys.argv[3]), float(sys.argv[4])
want = [c.strip() for c in vis.split(",") if c.strip()] or None
t0 = time.time(); said = False; last = None; last_change = t0
while True:
    try:
        p = json.load(urllib.request.urlopen("http://127.0.0.1:8081/api/pool", timeout=3))
    except Exception:
        sys.exit(0)
    acc = {}
    for m in p.get("models", []):
        if m.get("state") not in ("ready", "busy") or not m.get("cards"):
            continue
        share = (m.get("size_gib") or 0) / len(m["cards"])
        for c in m["cards"]:
            acc[str(c)] = acc.get(str(c), 0) + share
    extra = {}
    for c in p.get("cards", []):
        cid = str(c.get("id"))
        if want is None or cid in want:
            e = (c.get("live_used_gib") or 0) - acc.get(cid, 0)
            if e > slack:
                extra[cid] = e
    now = time.time()
    if not extra:
        if said:
            print("remote-llama: cards free after %.0fs" % (now - t0), file=sys.stderr)
        sys.exit(0)
    total = sum(extra.values())
    if last is None or abs(total - last) > 0.5:
        last, last_change = total, now
    if not said:
        print("remote-llama: waiting for memory still being released: " + " ".join("card%s=%.1fGiB" % kv for kv in extra.items()), file=sys.stderr)
        said = True
    if now - last_change >= steady:
        print("remote-llama: %.1f GiB held steady for %.0fs (another app?), starting" % (total, steady), file=sys.stderr); sys.exit(0)
    if now - t0 >= wait:
        print("remote-llama: still busy after %.0fs, starting anyway" % wait, file=sys.stderr); sys.exit(0)
    time.sleep(1)
PY
}
[[ $bench == 1 ]] || wait_vram_release

if [[ $bench == 1 ]]; then
  exec ssh -tt -i "$key" -p "$sport" \
    -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$known" \
    -o ServerAliveInterval=15 -o ServerAliveCountMax=3 \
    "${user}@${host}" "$rcmd"
fi

exec ssh -tt -i "$key" -p "$sport" \
  -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="$known" -o ConnectTimeout=5 \
  -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes \
  -L "${lport}:127.0.0.1:${lport}" \
  "${user}@${host}" "$rcmd"
