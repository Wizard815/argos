// argos-node lends a PC's GPUs to the main Argos.
//
// Run it on the second machine, next to (or inside) its llama.cpp:
//
//	argos-node serve      report this machine to Argos and run models it asks for
//	argos-node check      print what it found here and whether Argos answers
//	argos-node run -- …   used by Argos itself: run a model on a node and forward its port
//	argos-node split -- … used by Argos itself: run a model here, split over the nodes (RPC)
//
// The node dials in: every 5 seconds it posts its GPUs (total and used VRAM)
// and its .gguf files to ARGOS_URL/api/nodes/heartbeat. Argos's pool then
// plans with these cards too, and when it puts a model here it calls back on
// ARGOS_NODE_ADVERTISE to start llama-server. llama-server only listens on
// this machine's 127.0.0.1; Argos reaches it through this agent, with the
// shared token. Nothing else is run: the program is always the configured
// llama-server, never a shell.
package main

import (
	"fmt"
	"os"
)

var version = "dev"

func usage() {
	fmt.Fprint(os.Stderr, `argos-node: lend this PC's GPUs to the main Argos

  argos-node serve     report to Argos and run the models it places here
  argos-node check     show the GPUs and model files found, and test the link to Argos
  argos-node run -- <llama-server command>
                       (Argos runs this itself) run a model on a node, forward its port here
  argos-node split -- <llama-server command>
                       (Argos runs this itself) run a model here with some of its layers on
                       the nodes' GPUs (llama.cpp RPC)

Settings (environment):
  ARGOS_URL               the main Argos engine, e.g. http://192.168.20.5:8081 (required)
  ARGOS_NODE_TOKEN        shared secret, the same on Argos and every node (required)
  ARGOS_NODE_NAME         this node's name, e.g. pc2 (default: the host name)
  ARGOS_NODE_PC           the PC it runs on, e.g. codebox: nodes with the same PC show as one PC
                          (in Docker the host name is the container's, so set it there)
  ARGOS_NODE_GPU_NAMES    the GPUs' names, comma separated, for a driver that reports none
  ARGOS_NODE_ADVERTISE    where Argos reaches this agent, e.g. http://192.168.20.6:8089
  ARGOS_NODE_LISTEN       address to listen on (default :8089)
  ARGOS_NODE_LLAMA_SERVER llama-server to run (default: on PATH, else /app/llama-server)
  ARGOS_NODE_MODELS       model folders, comma separated (default /models)
  ARGOS_NODE_RESERVE_GIB  VRAM kept free on each card (default 1)
  ARGOS_NODE_COPY         off: Argos may not copy model files to or from this PC (default on;
                          the models folder must be writable, and copying on in Argos)
  ARGOS_NODE_COPY_URL     where Argos sends those files, e.g. this PC's direct-link address
                          http://10.0.0.2:8089 (default: ADVERTISE)
  ARGOS_NODE_RPC          off: never lend GPUs to a model split across PCs (default on)
  ARGOS_NODE_RPC_SERVER   ggml-rpc-server to run (default: on PATH or next to llama-server)
  ARGOS_NODE_RPC_HOST     address it listens on: the fast link's IP (default: ADVERTISE's host).
                          It has no login, so use a direct link or a trusted LAN only
  ARGOS_NODE_RPC_ADVERTISE the address Argos dials for it, when HOST is 0.0.0.0 (Docker)
  ARGOS_NODE_RPC_PORT     a fixed port for it (Docker maps it; one split at a time); default any free port
  ARGOS_NODE_RPC_CACHE    off: do not cache sent weights on this PC (default on)
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve()
	case "check":
		err = check()
	case "run":
		os.Exit(run(os.Args[2:]))
	case "split":
		os.Exit(split(os.Args[2:]))
	case "version", "-version", "--version":
		fmt.Println(version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "argos-node:", err)
		os.Exit(1)
	}
}
