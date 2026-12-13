// Command argos-blender runs Blender for Argos's "From a drawing" panel in a
// container of its own. Argos sends it the drawing and the settings
// (POST /run) and gets the models back; it keeps nothing. Use it when Blender
// shouldn't live inside the Argos container (Engines -> Others -> Blender ->
// "a service that is already running").
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/Wizard815/Argos/internal/draw/blender"
)

func main() {
	addr := flag.String("listen", envOr("ARGOS_BLENDER_LISTEN", ":8161"), "address to listen on")
	bin := flag.String("blender", envOr("ARGOS_BLENDER", "/opt/blender/blender"), "the Blender program")
	dir := flag.String("work", envOr("ARGOS_BLENDER_WORK", os.TempDir()), "scratch folder for jobs")
	flag.Parse()
	token := os.Getenv("ARGOS_BLENDER_TOKEN")
	if token == "" {
		log.Print("ARGOS_BLENDER_TOKEN is not set: anyone who can reach this port can run Blender jobs")
	}
	wk := &blender.Worker{Exec: &blender.Exec{Binary: *bin, WorkDir: *dir, Timeout: 30 * time.Minute}, Token: token, Dir: *dir}
	srv := &http.Server{Addr: *addr, Handler: wk.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("argos-blender listening on %s (blender %s)", *addr, *bin)
	log.Fatal(srv.ListenAndServe())
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
