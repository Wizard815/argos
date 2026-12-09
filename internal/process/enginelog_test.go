package process

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/enginelog"
)

func TestProcessCommand_WritesEngineLog(t *testing.T) {
	skipIfNoSimpleResponder(t)
	dir := t.TempDir()
	enginelog.SetDir(dir)
	t.Cleanup(func() { enginelog.SetDir("") })

	cmd, port := simpleResponderCmd(t, "-respond hello")
	p := newProcessCommand(t, config.ModelConfig{
		Cmd:                cmd,
		Proxy:              fmt.Sprintf("http://127.0.0.1:%d", port),
		CheckEndpoint:      "/health",
		HealthCheckTimeout: 10,
		Env:                []string{"HIP_VISIBLE_DEVICES=3", "API_TOKEN=nope"},
	})
	runErr := runAsync(t, p)
	if err := p.Stop(testStopTimeout); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	<-runErr

	files, _ := filepath.Glob(filepath.Join(dir, enginelog.CategoryModel, "*.log"))
	if len(files) != 1 {
		t.Fatalf("want one engine log, got %v", files)
	}
	b, _ := os.ReadFile(files[0])
	s := string(b)
	for _, want := range []string{"#argos model: " + t.Name(), "#argos gpus: HIP_VISIBLE_DEVICES=3", "API_TOKEN=[redacted]",
		"#argos ended: ", "#argos stopped_by_argos: yes"} {
		if !strings.Contains(s, want) {
			t.Errorf("engine log lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "nope") {
		t.Errorf("secret leaked:\n%s", s)
	}
}
