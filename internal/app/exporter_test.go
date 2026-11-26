package app_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neslip/go-data-exporter/internal/adapters/sink"
	"github.com/neslip/go-data-exporter/internal/adapters/source"
	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/domain"
	"github.com/neslip/go-data-exporter/internal/retry"
)

// fakeSource wraps the generator with failure injection and concurrency
// tracking.
type fakeSource struct {
	gen   source.Generator
	delay time.Duration

	mu        sync.Mutex
	transient map[string]int // key -> remaining transient failures
	permanent map[string]bool

	inFlight    atomic.Int32
	maxInFlight atomic.Int32
	calls       atomic.Int32
}

func newFakeSource(rows int) *fakeSource {
	return &fakeSource{gen: source.Generator{RowsPerTenant: rows}, transient: map[string]int{}, permanent: map[string]bool{}}
}

func (f *fakeSource) FetchPage(ctx context.Context, d, tenant, cursor string, limit int) (domain.Page, error) {
	f.calls.Add(1)
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxInFlight.Load()
		if n <= m || f.maxInFlight.CompareAndSwap(m, n) {
			break
		}
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return domain.Page{}, ctx.Err()
		}
	}

	key := tenant + "/" + d
	f.mu.Lock()
	if f.permanent[key] {
		f.mu.Unlock()
		return domain.Page{}, retry.Permanent(errors.New("source: status 403"))
	}
	if f.transient[key] > 0 {
		f.transient[key]--
		f.mu.Unlock()
		return domain.Page{}, errors.New("source: status 503")
	}
	f.mu.Unlock()
	return f.gen.Page(d, tenant, cursor, limit)
}

func noSleep(context.Context, time.Duration) error { return nil }

func newExporter(src app.Source, snk app.Sink, workers int) *app.Exporter {
	return app.NewExporter(src, snk, app.ExporterConfig{
		Workers:  workers,
		PageSize: 40,
		Retry:    retry.Policy{MaxAttempts: 4, Sleep: noSleep},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func job(tenants ...string) domain.Job {
	return domain.Job{
		ID:        "exp_test",
		Tenants:   tenants,
		Domains:   domain.DomainNames(),
		StartedAt: time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC),
	}
}

func readCSV(t *testing.T, data []byte) [][]string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	rows, err := csv.NewReader(zr).ReadAll()
	require.NoError(t, err)
	return rows
}

func TestExportAllTenantsAndDomains(t *testing.T) {
	src := newFakeSource(100)
	snk := sink.NewMemory()

	report, err := newExporter(src, snk, 3).Run(context.Background(), job("acme", "globex"), nil)
	require.NoError(t, err)
	require.Len(t, report.Tasks, 6)

	for _, task := range report.Tasks {
		require.True(t, task.OK(), task.Err)
		expectedRows := src.gen.Rows(task.Tenant)
		assert.Equal(t, expectedRows, task.Rows)
		assert.Equal(t, (expectedRows+39)/40, task.Pages)
		assert.Len(t, task.SHA256, 64)

		data, ok := snk.Get(task.Key)
		require.True(t, ok, "missing %s", task.Key)
		rows := readCSV(t, data)
		assert.Len(t, rows, expectedRows+1, "header + rows")
		schema, _ := domain.SchemaFor(task.Domain)
		assert.Equal(t, schema.Columns, rows[0])
	}
	assert.Equal(t, "exports/orders/tenant=acme/dt=2026-01-01/exp_test.csv.gz", report.Tasks[0].Key)

	raw, ok := snk.Get(report.ManifestKey)
	require.True(t, ok)
	var manifest struct {
		Files  []map[string]any `json:"files"`
		Errors []map[string]any `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	assert.Len(t, manifest.Files, 6)
	assert.Empty(t, manifest.Errors)
}

func TestTransientFailuresAreRetried(t *testing.T) {
	src := newFakeSource(50)
	src.transient["acme/orders"] = 3
	report, err := newExporter(src, sink.NewMemory(), 2).Run(context.Background(), job("acme"), nil)
	require.NoError(t, err)
	for _, task := range report.Tasks {
		assert.True(t, task.OK(), task.Err)
	}
}

func TestPermanentFailureIsolatedToItsTask(t *testing.T) {
	src := newFakeSource(50)
	src.permanent["globex/payments"] = true
	snk := sink.NewMemory()

	report, err := newExporter(src, snk, 2).Run(context.Background(), job("acme", "globex"), nil)
	require.NoError(t, err)

	failed := 0
	for _, task := range report.Tasks {
		if !task.OK() {
			failed++
			assert.Equal(t, "globex", task.Tenant)
			assert.Equal(t, "payments", task.Domain)
			assert.Contains(t, task.Err, "403")
		}
	}
	assert.Equal(t, 1, failed)

	j := job("acme", "globex")
	j.Tasks = report.Tasks
	j.Finalize(time.Now(), nil, nil)
	assert.Equal(t, domain.JobPartial, j.Status)

	raw, _ := snk.Get(report.ManifestKey)
	assert.Contains(t, string(raw), `"error": "fetching page 1: source: status 403"`)
}

func TestWorkerPoolBoundsConcurrency(t *testing.T) {
	src := newFakeSource(30)
	src.delay = 2 * time.Millisecond

	_, err := newExporter(src, sink.NewMemory(), 2).Run(context.Background(), job("t1", "t2", "t3", "t4", "t5"), nil)
	require.NoError(t, err)
	assert.LessOrEqual(t, src.maxInFlight.Load(), int32(2))
}

func TestCancellationStopsTheRun(t *testing.T) {
	src := newFakeSource(200)
	src.delay = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error)
	go func() {
		_, err := newExporter(src, sink.NewMemory(), 2).Run(ctx, job("t1", "t2", "t3", "t4"), nil)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after cancellation")
	}
	assert.Less(t, src.calls.Load(), int32(4*3*5), "should not fetch every page after cancel")
}

type stuckCursorSource struct{}

func (stuckCursorSource) FetchPage(context.Context, string, string, string, int) (domain.Page, error) {
	return domain.Page{Records: []domain.Record{{"id": "x"}}, NextCursor: "same"}, nil
}

func TestStuckCursorIsDetected(t *testing.T) {
	j := job("acme")
	j.Domains = []string{"orders"}
	report, err := newExporter(stuckCursorSource{}, sink.NewMemory(), 1).Run(context.Background(), j, nil)
	require.NoError(t, err)
	require.Len(t, report.Tasks, 1)
	assert.Contains(t, report.Tasks[0].Err, "same cursor")
}
