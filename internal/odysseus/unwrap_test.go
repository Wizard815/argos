package odysseus

import (
	"strings"
	"testing"
)

// Odysseus' Cookbook wraps llama.cpp serves in a MODEL_FILE prelude and a
// llama-cpp-python fallback (static/js/cookbook.js); presets saved that way
// used to fail import with a shell error.
func TestParseCommand_ModelFilePrelude(t *testing.T) {
	const cmd = `MODEL_FILE=$(printf %s ${HOME}'/.cache/huggingface/hub/models--Qwen--Qwen3-GGUF/snapshots/abc/Qwen3-8B-Q4_K_M.gguf') ` +
		`&& { [ -n "$MODEL_FILE" ] && [ -f "$MODEL_FILE" ]; } ` +
		`|| { echo "ERROR: No GGUF found on this host."; exit 1; } && ` +
		`HIP_VISIBLE_DEVICES=0,1 llama-server --model "$MODEL_FILE" --host 0.0.0.0 --port 8000 -ngl 99 -c 131072 ` +
		`--spec-type draft-mtp --spec-draft-n-max 3 ` +
		`|| python3 -m llama_cpp.server --model "$MODEL_FILE" --host 0.0.0.0 --port 8000`
	p, err := ParseCommand(cmd, false)
	if err != nil {
		t.Fatalf("ParseCommand: %v", err)
	}
	if p.Argv[0] != "llama-server" || p.ModelID != "qwen3-8b-q4_k_m" {
		t.Fatalf("argv0=%q model=%q", p.Argv[0], p.ModelID)
	}
	joined := strings.Join(p.Argv, " ")
	if strings.Contains(joined, "llama_cpp") || strings.Contains(joined, "||") || strings.Contains(joined, "'") {
		t.Errorf("fallback or quotes left: %s", joined)
	}
	if !strings.Contains(strings.Join(p.Env, " "), "HIP_VISIBLE_DEVICES=0,1") {
		t.Errorf("env lost: %v", p.Env)
	}
}

func TestParseCommand_SetupAndChainedExports(t *testing.T) {
	for _, cmd := range []string{
		`source '/opt/venv/bin/activate' && export HIP_VISIBLE_DEVICES='0,1' && llama-server --model /m/b.gguf --port 8080`,
		`eval "$(conda shell.bash hook)" && conda activate myenv && export HIP_VISIBLE_DEVICES=0,1 && llama-server --model /m/b.gguf --port 8080`,
	} {
		p, err := ParseCommand(cmd, false)
		if err != nil {
			t.Fatalf("ParseCommand(%q): %v", cmd, err)
		}
		if p.Argv[0] != "llama-server" || p.ModelID != "b" {
			t.Errorf("argv0=%q model=%q", p.Argv[0], p.ModelID)
		}
		if !strings.Contains(strings.Join(p.Env, " "), "HIP_VISIBLE_DEVICES=0,1") {
			t.Errorf("env lost: %v", p.Env)
		}
	}
}

func TestParseCommand_FindPreludeIsAClearError(t *testing.T) {
	const cmd = `MODEL_FILE=$({ find /m -name '*.gguf' 2>/dev/null | sort; } | head -1) && { [ -n "$MODEL_FILE" ]; } || { exit 1; } && llama-server --model "$MODEL_FILE" --port 1`
	if _, err := ParseCommand(cmd, false); err == nil || !strings.Contains(err.Error(), "model file") {
		t.Fatalf("want a model file error, got %v", err)
	}
}
