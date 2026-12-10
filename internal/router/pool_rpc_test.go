package router

import (
	"io"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/stretchr/testify/assert"
)

func TestPool_RPCWorkersTakePartOfAModel(t *testing.T) {
	conf := config.Config{Models: map[string]config.ModelConfig{"big": {VRAM: 70}, "other": {VRAM: 20}}}
	conf.Routing.Router.Settings.Pool = config.PoolConfig{Cards: []float64{32, 32}, ReserveGiB: 2, ProtectSeconds: 60, Placement: "auto",
		RPC: config.PoolRPCConfig{
			Workers: map[string]config.RPCWorkerConfig{"pc2-mi50": {Address: "10.0.0.6:50052", GiB: 15}, "p4": {Address: "127.0.0.1:50053"}},
			Models:  map[string][]string{"big": {"pc2-mi50", "p4"}},
		}}
	p := newPoolSwapper(conf, logmon.NewWriter(io.Discard), nil)
	assert.Equal(t, 55.0, p.sizes["big"], "the 15 GiB on pc2 is not counted on this machine's cards")
	assert.Equal(t, 20.0, p.sizes["other"])
}
