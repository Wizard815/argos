package odysseus

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOdysseus_SplitLorasReadsEveryForm(t *testing.T) {
	rest, loras := splitLoras([]string{"llama-server", "-m", "m.gguf", "--lora", "a.gguf,b.gguf",
		"--lora-scaled", "C:\\l\\c.gguf:0.5,d.gguf:1.2", "--lora-scaled", "e.gguf", "0.3", "--lora-init-without-apply", "-c", "4096"})
	assert.Equal(t, []string{"llama-server", "-m", "m.gguf", "-c", "4096"}, rest)
	assert.Equal(t, []loraUse{{"a.gguf", 1}, {"b.gguf", 1}, {"C:\\l\\c.gguf", 0.5}, {"d.gguf", 1.2}, {"e.gguf", 0.3}}, loras)
}

func TestOdysseus_LoraProfilesShareOneProcess(t *testing.T) {
	base := "llama-server -m /models/qwen/Qwen3-8B-Q4_K_M.gguf --port 8080 -c 8192"
	state := State{Presets: []Preset{
		{Label: "plain", Cmd: base},
		{Label: "pirate", Cmd: base + " --lora-scaled /models/loras/pirate.gguf:0.7"},
		{Label: "story", Cmd: base + " --lora-scaled /models/loras/story.gguf:1,/models/loras/pirate.gguf:0.3"},
		{Label: "big", Cmd: "llama-server -m /models/qwen/Qwen3-8B-Q4_K_M.gguf --port 8080 -c 32768 --lora /models/loras/pirate.gguf"},
		{Label: "lonely", Cmd: "llama-server -m /models/qwen/Qwen3-8B-Q4_K_M.gguf --port 8080 -c 4096 --lora /models/loras/pirate.gguf"},
	}}
	res, err := Build(state, Options{ListVariants: true})
	require.NoError(t, err)
	id := func(label string) string {
		for k := range res.Models {
			if len(k) > len(label) && k[len(k)-len(label)-2:] == "--"+label {
				return k
			}
		}
		t.Fatalf("no variant %s in %v", label, res.Models)
		return ""
	}
	plain, pirate, story := res.Models[id("plain")], res.Models[id("pirate")], res.Models[id("story")]
	host := plain["cmd"].(string)
	assert.Contains(t, host, "--lora /models/loras/pirate.gguf --lora /models/loras/story.gguf --lora-init-without-apply")
	assert.NotContains(t, host, "--lora-scaled")
	assert.Equal(t, host, pirate["cmd"])
	assert.Equal(t, map[string]any{"scales": []float64{0, 0}}, plain["lora"], "the first profile hosts")
	assert.Equal(t, map[string]any{"scales": []float64{0.7, 0}, "host": id("plain")}, pirate["lora"])
	assert.Equal(t, map[string]any{"scales": []float64{0.3, 1}, "host": id("plain")}, story["lora"])
	assert.NotContains(t, res.Models[id("big")], "lora", "another context size is another process")
	assert.NotContains(t, res.Models[id("lonely")], "lora", "a LoRA profile alone keeps its own command")
	assert.Contains(t, res.Models[id("lonely")]["cmd"], "--lora /models/loras/pirate.gguf")
}
