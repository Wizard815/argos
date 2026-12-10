// argos-node lends a PC's GPUs to the main Argos.
//
// Run it on the second machine, next to (or inside) its llama.cpp:
//
//	argos-node serve      report this machine to Argos and run models it asks for
//	argos-node check      print what it found here and whether Argos answers
//	argos-node run -- …   used by Argos itself: run a model on a node and forward its port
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

Settings (environment):
  ARGOS_URL               the main Argos engine, e.g. http://192.168.20.5:8081 (required)
  ARGOS_NODE_TOKEN        shared secret, the same on Argos and every node (required)
  ARGOS_NODE_NAME         this node's name, e.g. pc2 (default: the host name)
  ARGOS_NODE_ADVERTISE    where Argos reaches this agent, e.g. http://192.168.20.6:8089
  ARGOS_NODE_LISTEN       address to listen on (default :8089)
  ARGOS_NODE_LLAMA_SERVER llama-server to run (default: on PATH, else /app/llama-server)
  ARGOS_NODE_MODELS       model folders, comma separated (default /models)
  ARGOS_NODE_RESERVE_GIB  VRAM kept free on each card (default 1)
  ARGOS_NODE_RPC          rpc-servers to keep running for Argos's pool.rpc, e.g.
                          50052 (every device) or 50052=ROCm0,50053=CPU (off when empty)
  ARGOS_NODE_RPC_SERVER   rpc-server to run (default: ggml-rpc-server or rpc-server
                          on PATH, else in /app)
  ARGOS_NODE_RPC_HOST     address rpc-server listens on (default 0.0.0.0; it has no
                          password, so keep it on your LAN)
  ARGOS_NODE_RPC_CACHE    1 keeps big tensors in rpc-server's disk cache (-c)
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
