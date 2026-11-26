package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neslip/go-data-exporter/internal/adapters/sink"
	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/domain"
)

func TestJobsLifecycle(t *testing.T) {
	jobs := app.NewJobs(context.Background(), newExporter(newFakeSource(20), sink.NewMemory(), 2), []string{"orders", "shipments"})

	started, err := jobs.Start([]string{"acme", "globex"}, nil)
	require.NoError(t, err)
	assert.Equal(t, domain.JobRunning, started.Status)
	assert.Equal(t, []string{"orders", "shipments"}, started.Domains, "defaults to enabled domains")

	jobs.Wait()
	got, err := jobs.Get(started.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobSucceeded, got.Status)
	assert.Len(t, got.Tasks, 4)
	assert.NotEmpty(t, got.ManifestKey)
	assert.False(t, got.FinishedAt.IsZero())

	assert.Len(t, jobs.List(), 1)
	_, err = jobs.Get("missing")
	assert.ErrorIs(t, err, domain.ErrJobNotFound)
}

func TestJobsValidation(t *testing.T) {
	jobs := app.NewJobs(context.Background(), newExporter(newFakeSource(1), sink.NewMemory(), 1), []string{"orders"})

	tests := []struct {
		name    string
		tenants []string
		domains []string
		want    error
	}{
		{"no tenants", nil, nil, domain.ErrInvalidInput},
		{"unsafe tenant", []string{"../../etc"}, nil, domain.ErrInvalidInput},
		{"duplicated tenant", []string{"acme", "acme"}, nil, domain.ErrInvalidInput},
		{"unknown domain", []string{"acme"}, []string{"invoices"}, domain.ErrInvalidInput},
		{"disabled domain", []string{"acme"}, []string{"payments"}, domain.ErrDomainDisabled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := jobs.Start(tt.tenants, tt.domains)
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestJobsCancelledOnShutdown(t *testing.T) {
	src := newFakeSource(500)
	src.delay = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	jobs := app.NewJobs(ctx, newExporter(src, sink.NewMemory(), 1), domain.DomainNames())

	started, err := jobs.Start([]string{"acme", "globex"}, nil)
	require.NoError(t, err)
	cancel()
	jobs.Wait()

	got, err := jobs.Get(started.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.JobCancelled, got.Status)
}
