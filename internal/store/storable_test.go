package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func checkOddText(t *testing.T, dsn string) {
	st, err := New(dsn)
	require.NoError(t, err)
	defer st.Close()
	ctx := context.Background()
	e, err := st.InsertActivity(ctx, ActivityLogEntry{Model: "m", ErrorMsg: "half \xc3 and nul \x00."})
	require.NoError(t, err)
	require.NoError(t, st.InsertCapture(ctx, CaptureRecord{ID: e.ID, Model: "m", PromptText: "a\x00b", ReqBody: BodyText([]byte("x\x00y"))}))
	c, ok, err := st.GetCapture(ctx, e.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ab", c.PromptText)
	assert.Equal(t, "x\x00y", string(BodyBytes(c.ReqBody)))
}

func TestStore_OddTextIsStored(t *testing.T)    { checkOddText(t, "") }
func TestPostgres_OddTextIsStored(t *testing.T) { checkOddText(t, postgresDSN(t)) }
