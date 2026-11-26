package source

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neslip/go-data-exporter/internal/retry"
)

func TestGeneratorPaginatesEveryRowOnce(t *testing.T) {
	g := Generator{RowsPerTenant: 95}
	total := g.Rows("acme")
	require.GreaterOrEqual(t, total, 95)

	seen := map[string]bool{}
	cursor, pages := "", 0
	for {
		page, err := g.Page("orders", "acme", cursor, 20)
		require.NoError(t, err)
		pages++
		for _, r := range page.Records {
			id := r["id"].(string)
			assert.False(t, seen[id], "duplicate %s", id)
			seen[id] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	assert.Len(t, seen, total)
	assert.Equal(t, (total+19)/20, pages)
}

func TestGeneratorIsDeterministic(t *testing.T) {
	g := Generator{RowsPerTenant: 10}
	a, _ := g.Page("payments", "acme", "", 5)
	b, _ := g.Page("payments", "acme", "", 5)
	assert.Equal(t, a, b)
}

func TestGeneratorRejectsBadInput(t *testing.T) {
	g := Generator{RowsPerTenant: 10}
	_, err := g.Page("invoices", "acme", "", 5)
	assert.Error(t, err)
	_, err = g.Page("orders", "acme", "not-a-cursor!", 5)
	assert.ErrorIs(t, err, ErrInvalidCursor)
}

func TestHTTPClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/orders", r.URL.Path)
		assert.Equal(t, "acme", r.URL.Query().Get("tenant"))
		assert.Equal(t, "2", r.URL.Query().Get("limit"))
		switch r.URL.Query().Get("cursor") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items":       []map[string]any{{"id": "ord_1", "total": 9007199254740993}, {"id": "ord_2"}},
				"next_cursor": "c2",
			})
		case "c2":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"id": "ord_3"}}})
		}
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.URL, time.Second)
	first, err := c.FetchPage(context.Background(), "orders", "acme", "", 2)
	require.NoError(t, err)
	require.Len(t, first.Records, 2)
	assert.Equal(t, "c2", first.NextCursor)
	assert.Equal(t, json.Number("9007199254740993"), first.Records[0]["total"], "large integers must keep precision")

	second, err := c.FetchPage(context.Background(), "orders", "acme", "c2", 2)
	require.NoError(t, err)
	assert.Len(t, second.Records, 1)
	assert.Empty(t, second.NextCursor)
}

func TestHTTPClientErrorClassification(t *testing.T) {
	tests := []struct {
		status    int
		permanent bool
	}{
		{http.StatusServiceUnavailable, false},
		{http.StatusTooManyRequests, false},
		{http.StatusBadRequest, true},
		{http.StatusNotFound, true},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
		}))
		_, err := NewHTTPClient(srv.URL, time.Second).FetchPage(context.Background(), "orders", "acme", "", 10)
		srv.Close()
		require.Error(t, err)
		assert.Equal(t, tt.permanent, retry.IsPermanent(err), "status %d", tt.status)
	}
}
