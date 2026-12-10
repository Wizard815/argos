package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNode_ParseROCmStats(t *testing.T) {
	got := parseROCmStats([]byte(`{"card0": {"Temperature (Sensor edge) (C)": "45.0", "Temperature (Sensor junction) (C)": "52.0",
		"Average Graphics Package Power (W)": "120.0", "GPU use (%)": "80"},
		"card1": {"Temperature (Sensor edge) (C)": "38.0", "Current Socket Graphics Package Power (W)": "20.5", "GPU use (%)": "0"},
		"system": {"Driver version": "6.8"}}`))
	require.Len(t, got, 2)
	assert.Equal(t, cardStat{temp: 45, power: 120, busy: 80}, got["0"], "edge temperature, not junction")
	assert.Equal(t, cardStat{temp: 38, power: 20.5}, got["1"])
	assert.Nil(t, parseROCmStats([]byte("not json")))
}

func TestNode_ParseNvidiaStats(t *testing.T) {
	got := parseNvidiaStats("0, 61, 210.33, 97\n1, 40, 15.2, 0\n")
	assert.Equal(t, cardStat{temp: 61, power: 210.33, busy: 97}, got["0"])
	assert.Equal(t, cardStat{temp: 40, power: 15.2}, got["1"])
}

func TestNode_ReadSystemReportsThisMachine(t *testing.T) {
	a := newAgent(settings{models: []string{t.TempDir()}})
	s := a.readSystem()
	assert.Positive(t, s.Cores)
	assert.Positive(t, s.RAMTotalGiB)
	assert.Positive(t, s.DiskTotalGiB)
}
