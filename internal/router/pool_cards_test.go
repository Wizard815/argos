package router

import (
	"testing"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newCardPool is newNodePool plus a node "pc3" with two cards: a small T400 (card 0) and a big MI50 (card 1).
func newCardPool(t *testing.T, sizes map[string]float64, machines map[string][]string) *poolSwapper {
	t.Helper()
	p, reg := newNodePool(t, sizes, map[string]string{"small": "/app/models/small.gguf", "a": "/app/models/small.gguf"}, machines)
	require.NoError(t, reg.Update(nodes.Info{Name: "pc3", URL: "http://10.0.0.7:8089",
		GPUs:  []nodes.GPU{{ID: "0", Name: "T400", TotalGiB: 4}, {ID: "1", Name: "MI50", TotalGiB: 32}},
		Files: []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}}}))
	return p
}

func TestPool_PickNamesOneCardOnANode(t *testing.T) {
	p := newCardPool(t, map[string]float64{"small": 3}, map[string][]string{"small": {"pc3:1"}})
	assert.Equal(t, []string{"pc3:1"}, start(p, "small"), "the MI50, though the T400 has room too")
}

func TestPool_PickNamesOneCardHere(t *testing.T) {
	p := newCardPool(t, map[string]float64{"small": 3}, map[string][]string{"small": {"local:1"}})
	assert.Equal(t, []string{"1"}, start(p, "small"))
}

func TestPool_FullCardSpillsToTheNextPick(t *testing.T) {
	// 6 GiB does not fit the 4 GiB T400: the next entry, the MI50 on the same node, takes it
	p := newCardPool(t, map[string]float64{"small": 6}, map[string][]string{"small": {"pc3:0", "pc3:1", "local"}})
	assert.Equal(t, []string{"pc3:1"}, start(p, "small"))
}

func TestPool_SeveralCardsSplitTheModel(t *testing.T) {
	p := newCardPool(t, map[string]float64{"small": 40}, map[string][]string{"small": {"local:0+1"}})
	assert.ElementsMatch(t, []string{"0", "1"}, start(p, "small"), "40 GiB over both 31 GiB cards")
}

func TestPool_NodePickTakesCards(t *testing.T) {
	_, reg := newNodePool(t, nil, nil, nil)
	require.NoError(t, reg.SetPref("small", []string{"pc2:0", "local:0+1", "local"}))
	assert.Equal(t, []string{"pc2:0", "local:0+1", "local"}, reg.Pref("small"))
}
