#!/usr/bin/env python3
"""Train one LoRA on one GPU and write it as a GGUF that llama.cpp loads with --lora.

Run by server.py (one job at a time); it can also run by hand:

    python train.py --base /models/hf/google/gemma-4-E4B-it --data sft.jsonl \
        --out /models/loras/house/house-faith.gguf --work /work/jobs/x

The data is Overseer's SFT file (docs/training.md there): one conversation per line, OpenAI messages, tool calls
kept as tool calls. Only assistant turns marked ``"weight": 1`` (or with no weight) are learned; prompts and tool
output are context. Vision models (Gemma 4) train their text side only: the picture and audio towers stay as
they are, so the model's mmproj keeps working with the LoRA.

Progress goes to stdout as one JSON object per line ({"event": ...}); server.py reads it. The run pauses between
steps while the card is hotter than --max-temp, and stops (saving nothing) when --stop-file appears.
"""
from __future__ import annotations

import argparse
import glob
import json
import math
import os
import random
import re
import subprocess
import sys
import time

# The text side of every model family this trains: attention and MLP projections in the language model only.
# Vision/audio towers (vision_tower, audio_tower, multi_modal_projector, embed_vision...) never match.
# LFM2/LFM3 (Liquid) name theirs differently: attention out_proj, short-conv in_proj/out_proj, MLP w1/w2/w3.
TEXT_MODULES = r"(?:^|.*\.)(?:language_model|model\.layers|layers)\..*\.(?:q_proj|k_proj|v_proj|o_proj|gate_proj|up_proj|down_proj|out_proj|in_proj|w1|w2|w3)$"
NOT_TEXT = ("vision", "audio", "multi_modal", "mm_", "embed_vision", "embed_audio")


def say(event: str, **kw) -> None:
    print(json.dumps({"event": event, "t": round(time.time(), 1), **kw}), flush=True)


# ----- data ---------------------------------------------------------------------------------------------------
def _clean(m: dict) -> dict:
    """A message as chat templates want it: no Overseer extras, tool-call arguments as objects."""
    out = {k: v for k, v in m.items() if k in ("role", "content", "tool_calls", "tool_call_id", "name")}
    if out.get("content") is None:
        out["content"] = ""
    if isinstance(out.get("content"), list):  # OpenAI parts: keep the text, drop pictures (text-only training)
        out["content"] = "".join(p.get("text", "") for p in out["content"] if isinstance(p, dict))
    calls = []
    for c in out.get("tool_calls") or []:
        c = json.loads(json.dumps(c))
        fn = c.get("function") or {}
        if isinstance(fn.get("arguments"), str):
            try:
                fn["arguments"] = json.loads(fn["arguments"] or "{}")
            except ValueError:
                pass
        calls.append(c)
    if calls:
        out["tool_calls"] = calls
    else:
        out.pop("tool_calls", None)
    return out


def _learned(m: dict) -> bool:
    return m.get("role") == "assistant" and m.get("weight", 1) not in (0, 0.0, False)


def render(tok, msgs: list[dict], tools: list | None = None) -> str:
    # The tool list goes into the prompt the way the model server puts it there, or the model learns
    # to call tools it was never shown.
    kw = {"tokenize": False, **({"tools": tools} if tools else {})}
    try:
        return tok.apply_chat_template(msgs, enable_thinking=False, **kw)
    except TypeError:
        return tok.apply_chat_template(msgs, **kw)


def encode(tok, row: dict) -> tuple[list[int], list[int]]:
    """Token ids and labels for one conversation; labels are -100 except on learned assistant turns.

    The conversation is rendered one message longer at a time; the new text is that message. A template that
    rewrites earlier turns (some drop old reasoning) breaks that: then the whole conversation is kept as
    context and only its last assistant turn is learned."""
    msgs = row.get("messages") or []
    tools = row.get("tools") or None
    clean = [_clean(m) for m in msgs]
    ids: list[int] = []
    labels: list[int] = []
    prev = ""
    for i in range(len(msgs)):
        text = render(tok, clean[: i + 1], tools)
        if not text.startswith(prev):
            return _last_turn_only(tok, msgs, clean, tools)
        piece = tok(text[len(prev):], add_special_tokens=False)["input_ids"]
        ids += piece
        labels += piece if _learned(msgs[i]) else [-100] * len(piece)
        prev = text
    return ids, labels


def _last_turn_only(tok, msgs, clean, tools=None):
    last = max((i for i, m in enumerate(msgs) if _learned(m)), default=-1)
    if last < 0:
        return [], []
    head = render(tok, clean[:last], tools)
    full = render(tok, clean[: last + 1], tools)
    a = tok(head, add_special_tokens=False)["input_ids"]
    b = tok(full[len(head):] if full.startswith(head) else full, add_special_tokens=False)["input_ids"]
    return a + b, [-100] * len(a) + b


def load_rows(path: str) -> list[dict]:
    rows = []
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.strip()
            if not line:
                continue
            try:
                r = json.loads(line)
            except ValueError:
                say("warn", message=f"line {n} is not JSON; skipped")
                continue
            if isinstance(r, dict) and isinstance(r.get("messages"), list) and r["messages"]:
                rows.append(r)
    return rows


def build(tok, rows: list[dict], ctx: int) -> tuple[list, dict]:
    ex, cut, empty = [], 0, 0
    for r in rows:
        try:
            ids, labels = encode(tok, r)
        except Exception as e:  # noqa: BLE001 - one bad row must not stop the run
            say("warn", message=f"skipped a conversation: {e}")
            continue
        if len(ids) > ctx:
            ids, labels = ids[:ctx], labels[:ctx]
            cut += 1
        if not any(l != -100 for l in labels):
            empty += 1
            continue
        ex.append((ids, labels))
    learned = sum(sum(1 for l in L if l != -100) for _, L in ex)
    return ex, {"conversations": len(ex), "cut_to_context": cut, "nothing_to_learn": empty, "learned_tokens": learned,
                "tokens": sum(len(i) for i, _ in ex)}


# ----- the card -----------------------------------------------------------------------------------------------
def hottest(pci: str = "") -> float | None:
    """Hottest reading (junction, else edge) of the card at this PCI address, in deg C. Without an address: the
    hottest AMD card in the box, which is never lower than the one training."""
    pats = [f"/sys/bus/pci/devices/{pci}/hwmon/hwmon*"] if pci else ["/sys/class/drm/card*/device/hwmon/hwmon*"]
    best = None
    for pat in pats:
        for hw in glob.glob(pat):
            for lab in glob.glob(os.path.join(hw, "temp*_label")):
                try:
                    name = open(lab).read().strip()
                    if name not in ("junction", "edge", "mem"):
                        continue
                    v = int(open(lab.replace("_label", "_input")).read().strip()) / 1000
                except (OSError, ValueError):
                    continue
                best = v if best is None else max(best, v)
    return best


def pci_of(torch) -> str:
    try:
        p = torch.cuda.get_device_properties(0)
        bus, dev, dom = getattr(p, "pci_bus_id", None), getattr(p, "pci_device_id", 0), getattr(p, "pci_domain_id", 0)
        if bus is None:
            return ""
        return f"{dom:04x}:{bus:02x}:{dev:02x}.0"
    except Exception:  # noqa: BLE001
        return ""


# ----- training -----------------------------------------------------------------------------------------------
def load_peft(a, dtype, device: str):
    """The built-in way: Transformers loads the model, PEFT puts the LoRA on its text layers."""
    from peft import LoraConfig, get_peft_model

    model, _cfg = load_model(a.base, dtype, device)
    targets = text_targets(model)
    if not targets:
        return model, 0
    if hasattr(model, "gradient_checkpointing_enable"):
        model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
        if hasattr(model, "enable_input_require_grads"):
            model.enable_input_require_grads()
    lcfg = LoraConfig(r=a.rank, lora_alpha=a.alpha or 2 * a.rank, lora_dropout=0.0, target_modules=targets,
                      task_type="CAUSAL_LM")
    return get_peft_model(model, lcfg), len(targets)


def load_unsloth(a, dtype):
    """Unsloth loads the model and wraps it. 16-bit only: 4-bit needs bitsandbytes, which has no gfx906 build.
    The picture and audio towers are left alone, as in load_peft."""
    import torch
    from unsloth import FastModel

    model, _processor = FastModel.from_pretrained(
        model_name=a.base, max_seq_length=a.ctx, dtype=dtype, load_in_4bit=False,
        load_in_16bit=dtype == torch.float16)
    # The same layers as load_peft. Unsloth's own choice also takes the inner projections of Qwen3.5's linear
    # attention, and llama.cpp then refuses to load the LoRA.
    targets = text_targets(model)
    if not targets:
        return model, 0
    model = FastModel.get_peft_model(
        model, r=a.rank, lora_alpha=a.alpha or 2 * a.rank, lora_dropout=0.0, target_modules=targets,
        use_gradient_checkpointing="unsloth", random_state=a.seed)
    return model, sum(1 for _, m in model.named_modules() if hasattr(m, "lora_A"))


def load_model(base: str, dtype, device: str):
    import transformers as T
    cfg = T.AutoConfig.from_pretrained(base)
    tried = []
    for name in ("AutoModelForImageTextToText", "AutoModelForCausalLM"):
        cls = getattr(T, name, None)
        if cls is None:
            continue
        try:
            # Load on the CPU, then move: on gfx906 a direct device_map load hangs now and then.
            m = cls.from_pretrained(base, dtype=dtype, low_cpu_mem_usage=True)
            return m.to(device), cfg
        except (ValueError, KeyError) as e:
            tried.append(f"{name}: {e}")
    raise SystemExit("this model can't be loaded for training: " + " | ".join(tried))


def text_targets(model) -> list[str]:
    rx = re.compile(TEXT_MODULES)
    out = []
    for name, mod in model.named_modules():
        if rx.match(name) and not any(k in name for k in NOT_TEXT) and hasattr(mod, "weight"):
            out.append(name)
    return out


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--base", required=True, help="Hugging Face folder of the base model (safetensors)")
    ap.add_argument("--base-repo", default="", help="its Hugging Face repo id, written into the GGUF")
    ap.add_argument("--data", required=True)
    ap.add_argument("--out", required=True, help="the .gguf to write")
    ap.add_argument("--work", required=True, help="folder for the adapter and the log")
    ap.add_argument("--rank", type=int, default=16)
    ap.add_argument("--alpha", type=int, default=0, help="default: 2 x rank")
    ap.add_argument("--epochs", type=float, default=2)
    ap.add_argument("--lr", type=float, default=1e-4)
    ap.add_argument("--ctx", type=int, default=2048)
    ap.add_argument("--accum", type=int, default=8, help="conversations per optimizer step")
    ap.add_argument("--dtype", choices=["fp16", "fp32", "bf16"], default="fp16",
                    help="fp16 on the MI50 (it has no bf16 hardware); fp32 for small models or the CPU")
    ap.add_argument("--val-share", type=float, default=0.05)
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--max-temp", type=float, default=90, help="pause above this (deg C); 0 = never")
    ap.add_argument("--resume-temp", type=float, default=0, help="go on below this; default max-temp - 10")
    ap.add_argument("--stop-file", default="")
    ap.add_argument("--convert", default=os.environ.get("CONVERT_LORA", "/opt/llama.cpp/convert_lora_to_gguf.py"))
    ap.add_argument("--engine", choices=["peft", "unsloth"], default="peft",
                    help="unsloth: load and wrap the model with Unsloth (the argos-train-unsloth image)")
    ap.add_argument("--max-steps", type=int, default=0, help="stop after this many optimizer steps (tests)")
    a = ap.parse_args(argv)

    if a.engine == "unsloth":
        import unsloth  # noqa: F401 - patches torch and transformers, so it is imported before them

    import torch
    from transformers import AutoTokenizer

    random.seed(a.seed)
    torch.manual_seed(a.seed)
    device = "cuda" if torch.cuda.is_available() else "cpu"
    if device == "cpu" and a.dtype == "fp16":
        a.dtype = "fp32"  # fp16 matmuls on the CPU are slow and lose too much
    dtype = {"fp16": torch.float16, "fp32": torch.float32, "bf16": torch.bfloat16}[a.dtype]
    os.makedirs(a.work, exist_ok=True)
    stop = lambda: bool(a.stop_file) and os.path.exists(a.stop_file)  # noqa: E731

    say("stage", stage="data", message="reading the conversations")
    tok = AutoTokenizer.from_pretrained(a.base)
    rows = load_rows(a.data)
    if not rows:
        say("error", message="the data file has no conversations")
        return 2
    random.shuffle(rows)
    n_val = int(len(rows) * a.val_share) if len(rows) >= 40 else 0
    train_ex, info = build(tok, rows[n_val:], a.ctx)
    val_ex, _ = build(tok, rows[:n_val], a.ctx)
    say("data", **info, held_out=len(val_ex))
    if not train_ex:
        say("error", message="nothing to learn: no assistant turn with weight 1 fits the context")
        return 2

    say("stage", stage="load", message=f"loading the base model on {device} ({a.dtype})")
    if a.engine == "unsloth":
        model, layers = load_unsloth(a, dtype)
    else:
        model, layers = load_peft(a, dtype, device)
    if not layers:
        say("error", message="found no text layers to put a LoRA on")
        return 2
    model.config.use_cache = False
    # the adapter learns in fp32 whatever the base is in; only the base runs in fp16
    for p in model.parameters():
        if p.requires_grad:
            p.data = p.data.float()
    trainable = sum(p.numel() for p in model.parameters() if p.requires_grad)
    say("model", trainable=trainable, layers=layers, device=device, engine=a.engine,
        card=os.environ.get("HIP_VISIBLE_DEVICES", os.environ.get("CUDA_VISIBLE_DEVICES", "")))

    params = [p for p in model.parameters() if p.requires_grad]
    opt = torch.optim.AdamW(params, lr=a.lr, weight_decay=0.0)
    total = max(1, math.ceil(len(train_ex) * a.epochs / a.accum))
    if a.max_steps:
        total = min(total, a.max_steps)
    warm = max(1, total // 20)
    sched = torch.optim.lr_scheduler.LambdaLR(
        opt, lambda s: (s + 1) / warm if s < warm else 0.1 + 0.9 * 0.5 * (1 + math.cos(math.pi * (s - warm) / max(1, total - warm))))
    scaler = torch.amp.GradScaler(device, enabled=(a.dtype == "fp16" and device == "cuda"))
    pci = pci_of(torch) if device == "cuda" else ""
    resume = a.resume_temp or (a.max_temp - 10)

    def cool_down() -> bool:
        if not a.max_temp or device != "cuda":
            return True
        t = hottest(pci)
        if t is None or t <= a.max_temp:
            return True
        say("paused", temp=t, message=f"card at {t:.0f} °C, over {a.max_temp:.0f}: waiting for {resume:.0f}")
        while True:
            if stop():
                return False
            time.sleep(5)
            t = hottest(pci)
            if t is None or t <= resume:
                say("resumed", temp=t)
                return True

    def run(ids, labels):
        x = torch.tensor([ids], device=device)
        y = torch.tensor([labels], device=device)
        with torch.autocast(device_type=device, dtype=dtype, enabled=(dtype != torch.float32)):
            return model(input_ids=x, labels=y).loss

    say("stage", stage="train", message=f"{total} steps of {a.accum} conversations", steps=total)
    model.train()
    order: list = []
    step, t0, seen = 0, time.time(), 0
    while step < total:
        if not order:
            order = list(range(len(train_ex)))
            random.shuffle(order)
        acc_loss, n = 0.0, 0
        for _ in range(a.accum):
            if not order:
                break
            ids, labels = train_ex[order.pop()]
            loss = run(ids, labels) / a.accum
            if not torch.isfinite(loss):
                say("warn", message="a conversation gave an endless loss; skipped")
                continue
            scaler.scale(loss).backward()
            acc_loss += loss.item() * a.accum
            n += 1
            seen += 1
        scaler.unscale_(opt)
        torch.nn.utils.clip_grad_norm_(params, 1.0)
        scaler.step(opt)
        scaler.update()
        opt.zero_grad(set_to_none=True)
        sched.step()
        step += 1
        el = time.time() - t0
        say("step", step=step, steps=total, loss=round(acc_loss / max(1, n), 4), lr=sched.get_last_lr()[0],
            epoch=round(seen / len(train_ex), 3), seconds=round(el, 1),
            eta=round(el / step * (total - step)), temp=hottest(pci) if device == "cuda" else None)
        if stop() or not cool_down():
            say("stopped", message="stopped; nothing was saved")
            return 3

    val = None
    if val_ex:
        model.eval()
        with torch.no_grad():
            val = sum(run(i, l).item() for i, l in val_ex) / len(val_ex)
        say("eval", val_loss=round(val, 4), held_out=len(val_ex))

    say("stage", stage="save", message="writing the adapter")
    adir = os.path.join(a.work, "adapter")
    model.save_pretrained(adir)
    _fix_adapter_config(adir, a.base_repo, os.path.splitext(os.path.basename(a.out))[0])
    del model, opt
    if device == "cuda":
        torch.cuda.empty_cache()

    say("stage", stage="convert", message="converting to GGUF")
    os.makedirs(os.path.dirname(os.path.abspath(a.out)), exist_ok=True)
    tmp = a.out + ".part"
    cmd = [sys.executable, a.convert, adir, "--base", a.base, "--outfile", tmp, "--outtype", "f16"]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0 or not os.path.exists(tmp):
        say("error", message="converting to GGUF failed: " + (r.stderr or r.stdout)[-1500:])
        return 4
    os.replace(tmp, a.out)
    say("done", out=a.out, bytes=os.path.getsize(a.out), val_loss=None if val is None else round(val, 4),
        steps=step, seconds=round(time.time() - t0, 1))
    return 0


def _fix_adapter_config(adir: str, repo: str, name: str) -> None:
    """Name the base by its Hugging Face repo, not the folder it was read from, so the GGUF says what it is for.

    The converter reads the GGUF's name, base model and tags from the adapter's README (PEFT writes one naming the
    local folder): this replaces it with one that names the repo and the LoRA."""
    if not repo:
        return
    p = os.path.join(adir, "adapter_config.json")
    try:
        d = json.load(open(p))
        d["base_model_name_or_path"] = repo
        json.dump(d, open(p, "w"), indent=2)
    except (OSError, ValueError):
        pass
    with open(os.path.join(adir, "README.md"), "w", encoding="utf-8") as f:
        f.write(f"---\nmodel_name: {name}\nbase_model: {repo}\nlibrary_name: peft\ntags:\n- lora\n- argos-train\n---\n\n"
                f"# {name}\n\nA LoRA for {repo}, trained in Argos (Models -> Train) on the house's own conversations.\n")

if __name__ == "__main__":
    sys.exit(main())
