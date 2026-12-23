//go:build !windows

package process

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProcessCommand_LaunchGuardStopsTheCommand(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	SetLaunchGuard(func(id string, argv, _ []string) error {
		assert.Equal(t, "touch", argv[0])
		return errors.New(id + " is offline")
	})
	t.Cleanup(func() { SetLaunchGuard(nil) })

	log := logmon.NewWriter(io.Discard)
	p, err := New(context.Background(), "m", config.ModelConfig{Cmd: "touch " + mark, Proxy: "http://127.0.0.1:1", CheckEndpoint: "none"}, log, log)
	require.NoError(t, err)
	assert.ErrorContains(t, p.doStart(context.Background(), time.Second).err, "m is offline")
	_, err = os.Stat(mark)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
