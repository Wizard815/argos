package odysseus

import (
	"slices"
	"strconv"
	"strings"
)

// LoRA profiles: variants of one model whose commands differ only in their
// LoRAs share one process. The first of them becomes the host: its command
// loads every LoRA the group uses, switched off (--lora-init-without-apply).
// Every member, the host too, gets "lora.scales": the strength of each of those
// LoRAs, 0 for the ones it does not use; the others also get "lora.host". The
// engine then sets the request's "lora" field and sends it to the host
// (internal/server/lorashare.go). Picking another LoRA profile switches LoRAs
// per request, with no unload and reload.
//
// Anything else that differs (context, cache type, env, GPUs) keeps profiles
// apart: they are different processes.

type madeVariant struct {
	id     string
	parsed Parsed
}

type loraUse struct {
	file  string
	scale float64
}

// splitLoras takes the LoRA flags out of a command: --lora FILE[,FILE],
// --lora-scaled FILE:SCALE[,...] (or the old FILE SCALE form) and
// --lora-init-without-apply.
func splitLoras(argv []string) (rest []string, loras []loraUse) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		flag, val, inline := strings.Cut(a, "=")
		switch flag {
		case "--lora-init-without-apply":
			continue
		case "--lora", "--lora-scaled":
			if !inline {
				if i+1 >= len(argv) {
					rest = append(rest, a)
					continue
				}
				i++
				val = argv[i]
			}
			for _, item := range strings.Split(val, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				use := loraUse{file: item, scale: 1}
				if flag == "--lora-scaled" {
					if k := strings.LastIndex(item, ":"); k > 0 {
						if f, err := strconv.ParseFloat(item[k+1:], 64); err == nil {
							use = loraUse{file: item[:k], scale: f}
						}
					} else if !inline && i+1 < len(argv) {
						if f, err := strconv.ParseFloat(argv[i+1], 64); err == nil {
							use.scale = f
							i++
						}
					}
				}
				loras = append(loras, use)
			}
		default:
			rest = append(rest, a)
		}
	}
	return rest, loras
}

func shareLoras(res *Result, made []madeVariant) {
	type group struct {
		ids   []string
		rest  []string
		env   []string
		loras map[string][]loraUse
	}
	var order []string
	groups := map[string]*group{}
	for _, v := range made {
		rest, loras := splitLoras(v.parsed.Argv)
		key := v.parsed.ModelID + "\x02" + strings.Join(v.parsed.Env, "\x00") + "\x01" + strings.Join(rest, "\x00")
		g := groups[key]
		if g == nil {
			g = &group{rest: rest, env: v.parsed.Env, loras: map[string][]loraUse{}}
			groups[key] = g
			order = append(order, key)
		}
		g.ids = append(g.ids, v.id)
		g.loras[v.id] = loras
	}
	for _, key := range order {
		g := groups[key]
		var files []string
		for _, id := range g.ids {
			for _, l := range g.loras[id] {
				if !slices.Contains(files, l.file) {
					files = append(files, l.file)
				}
			}
		}
		if len(g.ids) < 2 || len(files) == 0 {
			continue
		}
		host := g.ids[0]
		argv := slices.Clone(g.rest)
		for _, f := range files {
			argv = append(argv, "--lora", f)
		}
		argv = append(argv, "--lora-init-without-apply")
		cmd := SplitCommand(argv)
		for _, id := range g.ids {
			scales := make([]float64, len(files))
			for _, l := range g.loras[id] {
				scales[slices.Index(files, l.file)] = l.scale
			}
			share := map[string]any{"scales": scales}
			if id != host {
				share["host"] = host
			}
			res.Models[id]["cmd"] = cmd
			res.Models[id]["lora"] = share
		}
	}
}
