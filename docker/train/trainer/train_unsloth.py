#!/usr/bin/env python3
"""train.py with Unsloth loading the model and adding the LoRA. Same arguments, data, progress lines and GGUF output.

Runs in the argos-train-unsloth container (docker/train/unsloth), which sets TRAIN_SCRIPT to this file.
16-bit LoRA only: 4-bit on the MI50 needs a bitsandbytes built from source.
"""
from __future__ import annotations

import sys

import train


def prepare(a, dtype, device: str) -> tuple:
    from unsloth import FastModel  # before transformers and peft, so Unsloth can patch them

    model, _processor = FastModel.from_pretrained(a.base, max_seq_length=a.ctx, dtype=dtype, load_in_4bit=False,
                                                  device_map={"": 0} if device == "cuda" else "cpu")
    targets = train.text_targets(model)  # the same layers Argos's trainer picks: text only, vision left alone
    if not targets:
        return model, []
    model.config.use_cache = False
    model = FastModel.get_peft_model(model, r=a.rank, lora_alpha=a.alpha or 2 * a.rank, lora_dropout=0.0,
                                     target_modules=targets, finetune_vision_layers=False,
                                     use_gradient_checkpointing="unsloth", random_state=a.seed)
    return model, targets


train.prepare = prepare

if __name__ == "__main__":
    sys.exit(train.main())
