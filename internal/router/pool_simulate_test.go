package router

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSimulate_UsesNodePicksAndEvicts(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"a": 30, "b": 30, "c": 30, "small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2"}})

	res, err := p.simulate([]SimStep{
		{Op: "request", Model: "a"}, {Op: "finish", Model: "a"},
		{Op: "request", Model: "b"}, {Op: "finish", Model: "b"},
		{Op: "request", Model: "small"},
		{Op: "wait", Minutes: 30},
		{Op: "request", Model: "c"},
	}, SimOverrides{}, nil)
	require.NoError(t, err)
	require.Len(t, res, 7)

	assert.Equal(t, "loaded", res[0].Result)
	assert.Equal(t, []string{"pc2:0"}, res[4].Cards, "small follows its node pick")
	assert.Equal(t, "loaded", res[6].Result)
	assert.Len(t, res[6].Evicted, 1, "c needs one of a or b out, not small on pc2")
	assert.NotContains(t, res[6].Evicted, "small")
	assert.Empty(t, p.placed, "the real pool is not touched")
}

func TestSimulate_BusyModelMakesTheRequestWait(t *testing.T) {
	p, _ := newTestCardPool([]float64{31}, map[string]float64{"a": 30, "b": 30})
	res, err := p.simulate([]SimStep{
		{Op: "request", Model: "a"},
		{Op: "request", Model: "b"},
		{Op: "finish", Model: "a"},
	}, SimOverrides{}, nil)
	require.NoError(t, err)
	assert.Equal(t, "queued", res[1].Result)
	require.Len(t, res[2].Drained, 1)
	assert.Contains(t, res[2].Drained[0], "evicting a")
	assert.Empty(t, res[2].State.Queue)
}

func TestSimulate_OverridesSizesAndPersistent(t *testing.T) {
	p, _ := newTestCardPool([]float64{31}, map[string]float64{"a": 30, "b": 30})
	res, err := p.simulate([]SimStep{
		{Op: "request", Model: "a"}, {Op: "finish", Model: "a"},
		{Op: "request", Model: "b"},
	}, SimOverrides{Sizes: map[string]float64{"a": 10, "b": 10}}, nil)
	require.NoError(t, err)
	assert.Empty(t, res[2].Evicted, "10 + 10 fit on 31")

	res, err = p.simulate([]SimStep{
		{Op: "request", Model: "a"}, {Op: "finish", Model: "a"},
		{Op: "request", Model: "b"},
	}, SimOverrides{Persistent: []string{"a"}}, nil)
	require.NoError(t, err)
	assert.NotContains(t, res[2].Evicted, "a", "a persistent model is never evicted")
}

func TestSimulate_UnknownModelAndBadStep(t *testing.T) {
	p, _ := newTestCardPool([]float64{31}, map[string]float64{"a": 3})
	res, err := p.simulate([]SimStep{{Op: "request", Model: "nope"}, {Op: "jump", Model: "a"}, {Op: "finish", Model: "a"}}, SimOverrides{}, nil)
	require.NoError(t, err)
	for _, r := range res {
		assert.Equal(t, "error", r.Result)
	}
	_, err = p.simulate(nil, SimOverrides{}, nil)
	assert.Error(t, err)
}
