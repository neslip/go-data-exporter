package sink

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocal(t *testing.T) {
	dir := t.TempDir()
	l := Local{Dir: dir}

	require.NoError(t, l.Put(context.Background(), "exports/orders/tenant=acme/file.csv.gz", bytes.NewReader([]byte("data")), 4, "application/gzip"))
	got, err := os.ReadFile(filepath.Join(dir, "exports", "orders", "tenant=acme", "file.csv.gz"))
	require.NoError(t, err)
	assert.Equal(t, "data", string(got))

	assert.Error(t, l.Put(context.Background(), "../escape", bytes.NewReader(nil), 0, ""))
}

// TestS3 points the real SDK client at a fake S3 endpoint to verify bucket,
// key, headers and body without needing LocalStack.
func TestS3(t *testing.T) {
	var (
		mu   sync.Mutex
		path string
		ct   string
		body []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, http.MethodPut, r.Method)
		path = r.URL.Path
		ct = r.Header.Get("Content-Type")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	s, err := NewS3(context.Background(), S3Options{Bucket: "datalake", Region: "us-east-1", Endpoint: srv.URL})
	require.NoError(t, err)

	payload := []byte("gzip-bytes")
	require.NoError(t, s.Put(context.Background(), "exports/orders/x.csv.gz", bytes.NewReader(payload), int64(len(payload)), "application/gzip"))

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "/datalake/exports/orders/x.csv.gz", path)
	assert.Equal(t, "application/gzip", ct)
	assert.True(t, strings.Contains(string(body), "gzip-bytes"))
}

func TestS3RequiresBucket(t *testing.T) {
	_, err := NewS3(context.Background(), S3Options{Region: "us-east-1"})
	assert.Error(t, err)
}

func TestMemory(t *testing.T) {
	m := NewMemory()
	require.NoError(t, m.Put(context.Background(), "b", bytes.NewReader([]byte("2")), 1, ""))
	require.NoError(t, m.Put(context.Background(), "a", bytes.NewReader([]byte("1")), 1, ""))
	assert.Equal(t, []string{"a", "b"}, m.Keys())
	got, ok := m.Get("a")
	assert.True(t, ok)
	assert.Equal(t, "1", string(got))
}
