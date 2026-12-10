package process

import (
	"os"
	"os/exec"
	"strings"
)

// NodeEnv is set in a model's launch environment (by the pool's placement)
// when it runs on another machine: the argos-node it runs on.
const NodeEnv = "ARGOS_NODE"

// SplitEnv is set when a model runs here with some of its layers on other
// PCs' GPUs (llama.cpp RPC): JSON, one entry per node (name, url, gpus).
// argos-node split asks each node for a ggml-rpc-server, then runs the
// command here with --rpc pointing at them.
const SplitEnv = "ARGOS_SPLIT"

// NodeRunner is the argos-node binary that runs a model on a node for Argos.
// Empty finds argos-node on the PATH, then /app/bin/argos-node.
var NodeRunner = ""

// nodeRunArgs puts "argos-node run --" in front of a command placed on a
// node. The command keeps its own words (llama-server, or a launcher such as
// remote-llama rocm): argos-node drops them and runs the node's llama-server
// with the same flags.
func nodeRunArgs(args, env []string) []string {
	if len(args) == 0 {
		return args
	}
	verb := "run"
	switch {
	case envLast(env, SplitEnv) != "":
		verb = "split"
	case envLast(env, NodeEnv) == "":
		return args
	}
	bin := NodeRunner
	if bin == "" {
		if found, err := exec.LookPath("argos-node"); err == nil {
			bin = found
		} else if _, err := os.Stat("/app/bin/argos-node"); err == nil {
			bin = "/app/bin/argos-node"
		} else {
			bin = "argos-node"
		}
	}
	return append([]string{bin, verb, "--"}, args...)
}

// envLast is the last value of key in env, "" when it is not set.
func envLast(env []string, key string) string {
	v := ""
	for _, e := range env {
		if val, ok := strings.CutPrefix(e, key+"="); ok {
			v = val
		}
	}
	return v
}
