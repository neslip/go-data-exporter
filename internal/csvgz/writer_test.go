package csvgz

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neslip/go-data-exporter/internal/domain"
)

func TestWriter(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf, []string{"id", "total", "note", "paid", "at", "missing"})
	require.NoError(t, err)

	require.NoError(t, w.Write(domain.Record{
		"id":    "ord_1",
		"total": json.Number("150000"),
		"note":  `contains, comma and "quotes"`,
		"paid":  true,
		"at":    time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		"extra": "dropped",
	}))
	require.NoError(t, w.Write(domain.Record{"id": "ord_2", "total": 12.5}))
	require.NoError(t, w.Close())
	assert.Equal(t, 2, w.Rows())

	zr, err := gzip.NewReader(&buf)
	require.NoError(t, err)
	out, err := io.ReadAll(zr)
	require.NoError(t, err)

	want := "id,total,note,paid,at,missing\n" +
		`ord_1,150000,"contains, comma and ""quotes""",true,2026-01-01T12:00:00Z,` + "\n" +
		"ord_2,12.5,,,,\n"
	assert.Equal(t, want, string(out))
}

func TestEmptyExportStillHasHeader(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf, []string{"id"})
	require.NoError(t, err)
	require.NoError(t, w.Close())

	zr, err := gzip.NewReader(&buf)
	require.NoError(t, err)
	out, _ := io.ReadAll(zr)
	assert.Equal(t, "id\n", string(out))
	assert.Zero(t, w.Rows())
}
