// argos-comfy lets Argos serve ComfyUI workflows as image and 3D models.
//
// Used as a model's cmd: Argos starts it when a request for the model comes
// in, it answers /v1/images/generations, /v1/images/edits and
// /v1/meshes/generations by filling a saved workflow template and running it
// on ComfyUI, and when Argos stops it (ttl, swap, unload) it asks ComfyUI to
// unload its models so the VRAM goes back to llama-server.
//
//	argos-comfy serve --listen :${PORT} --comfy http://comfyui:8188 --workflows /data/comfy/workflows
//	argos-comfy free  --comfy http://comfyui:8188
//	argos-comfy check --comfy http://comfyui:8188 --workflows /data/comfy/workflows
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/comfy"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "free":
		err = free(os.Args[2:])
	case "check":
		err = check(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "argos-comfy:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: argos-comfy serve|free|check [flags]
  serve  answer image and 3D requests from saved ComfyUI workflows (a model's cmd)
  free   unload ComfyUI's models to give the VRAM back (a model's cmdStop)
  check  load the templates and list the ComfyUI nodes they need that are missing`)
}

func defaultComfy() string {
	if v := os.Getenv("COMFYUI_URL"); v != "" {
		return v
	}
	return "http://comfyui:8188"
}

func loadTemplates(workflow, workflows string) (map[string]*comfy.Template, *comfy.Template, error) {
	switch {
	case workflow != "":
		t, err := comfy.LoadTemplate(workflow)
		if err != nil {
			return nil, nil, err
		}
		return map[string]*comfy.Template{t.Name: t}, t, nil
	case workflows != "":
		ts, err := comfy.LoadDir(workflows)
		return ts, nil, err
	}
	return nil, nil, errors.New("give --workflow FILE or --workflows DIR")
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", ":8188", "address to answer on (use :${PORT} in Argos)")
	base := fs.String("comfy", defaultComfy(), "ComfyUI URL (env COMFYUI_URL)")
	workflow := fs.String("workflow", "", "one template: every request uses it")
	workflows := fs.String("workflows", "", "folder of templates: the request's model name picks <name>.json")
	timeout := fs.Duration("timeout", 20*time.Minute, "longest one request may take (a textured mesh can take minutes)")
	freeOnExit := fs.Bool("free-on-exit", true, "unload ComfyUI's models when Argos stops this model")
	fs.Parse(args)

	all, single, err := loadTemplates(*workflow, *workflows)
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "argos-comfy ", log.LstdFlags)
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	logger.Printf("ComfyUI %s, workflows: %s", *base, strings.Join(names, ", "))

	client := comfy.NewClient(*base)
	s := &comfy.Server{Client: client, Templates: all, Single: single, Timeout: *timeout, Log: logger}
	srv := &http.Server{Addr: *listen, Handler: s.Handler(), ReadHeaderTimeout: 30 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
	if *freeOnExit {
		if err := client.Free(sctx); err != nil {
			logger.Printf("free on exit: %v", err)
		} else {
			logger.Printf("asked ComfyUI to unload its models")
		}
	}
	return nil
}

func free(args []string) error {
	fs := flag.NewFlagSet("free", flag.ExitOnError)
	base := fs.String("comfy", defaultComfy(), "ComfyUI URL (env COMFYUI_URL)")
	fs.Parse(args)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return comfy.NewClient(*base).Free(ctx)
}

func check(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	base := fs.String("comfy", defaultComfy(), "ComfyUI URL (env COMFYUI_URL); empty = only read the templates")
	workflow := fs.String("workflow", "", "one template")
	workflows := fs.String("workflows", "", "folder of templates")
	fs.Parse(args)
	all, _, err := loadTemplates(*workflow, *workflows)
	if err != nil {
		return err
	}
	var have map[string]bool
	if *base != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if have, err = comfy.NewClient(*base).NodeTypes(ctx); err != nil {
			return err
		}
	}
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	bad := 0
	for _, n := range names {
		t := all[n]
		line := fmt.Sprintf("%-16s %-5s vars: %s", n, t.Kind, strings.Join(t.Vars(), " "))
		if have != nil {
			if miss := t.Missing(have); len(miss) > 0 {
				bad++
				line += "\n  missing nodes: " + strings.Join(miss, ", ")
			}
		}
		fmt.Println(line)
	}
	if bad > 0 {
		return fmt.Errorf("%d workflow(s) need nodes this ComfyUI doesn't have: install the custom nodes (docker/comfyui/README.md)", bad)
	}
	return nil
}
