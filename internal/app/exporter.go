// Package app contains the export use cases: running an export across
// tenants and domains, and tracking jobs.
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/neslip/go-data-exporter/internal/csvgz"
	"github.com/neslip/go-data-exporter/internal/domain"
	"github.com/neslip/go-data-exporter/internal/retry"
)

type Source interface {
	FetchPage(ctx context.Context, domainName, tenant, cursor string, limit int) (domain.Page, error)
}

type Sink interface {
	Put(ctx context.Context, key string, body io.ReadSeeker, size int64, contentType string) error
}

type ExporterConfig struct {
	Workers  int
	PageSize int
	Prefix   string
	Retry    retry.Policy
	TempDir  string
}

type Exporter struct {
	src    Source
	sink   Sink
	cfg    ExporterConfig
	now    func() time.Time
	logger *slog.Logger
}

func NewExporter(src Source, sink Sink, cfg ExporterConfig, logger *slog.Logger) *Exporter {
	if cfg.Workers <= 0 {
		cfg.Workers = 4
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = 500
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "exports"
	}
	if cfg.Retry.MaxAttempts <= 0 {
		cfg.Retry = retry.Policy{MaxAttempts: 5, BaseDelay: 200 * time.Millisecond, MaxDelay: 5 * time.Second}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Exporter{src: src, sink: sink, cfg: cfg, now: func() time.Time { return time.Now().UTC() }, logger: logger}
}

// Report is the outcome of one Run.
type Report struct {
	Tasks       []domain.TaskResult
	ManifestKey string
}

// Run exports every (tenant, domain) pair. Tenants are processed in parallel
// by a bounded worker pool; domains within a tenant run sequentially to cap
// the load each tenant puts on the source. progress is called from a single
// goroutine as tasks finish.
func (e *Exporter) Run(ctx context.Context, job domain.Job, progress func(domain.TaskResult)) (Report, error) {
	tenants := make(chan string)
	results := make(chan domain.TaskResult)

	var wg sync.WaitGroup
	for range min(e.cfg.Workers, len(job.Tenants)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tenant := range tenants {
				for _, d := range job.Domains {
					if ctx.Err() != nil {
						return
					}
					results <- e.exportOne(ctx, job, tenant, d)
				}
			}
		}()
	}

	go func() {
		defer close(tenants)
		for _, t := range job.Tenants {
			select {
			case tenants <- t:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	var report Report
	for r := range results {
		report.Tasks = append(report.Tasks, r)
		if progress != nil {
			progress(r)
		}
	}
	sort.Slice(report.Tasks, func(i, j int) bool {
		a, b := report.Tasks[i], report.Tasks[j]
		if a.Tenant != b.Tenant {
			return a.Tenant < b.Tenant
		}
		return a.Domain < b.Domain
	})

	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	key, err := e.writeManifest(ctx, job, report.Tasks)
	report.ManifestKey = key
	return report, err
}

func (e *Exporter) exportOne(ctx context.Context, job domain.Job, tenant, domainName string) domain.TaskResult {
	start := time.Now()
	res := domain.TaskResult{
		Tenant: tenant,
		Domain: domainName,
		Key: fmt.Sprintf("%s/%s/tenant=%s/dt=%s/%s.csv.gz",
			e.cfg.Prefix, domainName, tenant, job.StartedAt.Format("2006-01-02"), job.ID),
	}
	fail := func(err error) domain.TaskResult {
		res.Err = err.Error()
		res.Duration = time.Since(start)
		e.logger.Warn("task failed", "job_id", job.ID, "tenant", tenant, "domain", domainName, "err", err)
		return res
	}

	schema, ok := domain.SchemaFor(domainName)
	if !ok {
		return fail(fmt.Errorf("unknown domain %q", domainName))
	}

	f, err := os.CreateTemp(e.cfg.TempDir, "export-*.csv.gz")
	if err != nil {
		return fail(err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()

	hash := sha256.New()
	w, err := csvgz.NewWriter(io.MultiWriter(f, hash), schema.Columns)
	if err != nil {
		return fail(err)
	}

	cursor := ""
	for {
		var page domain.Page
		err := retry.Do(ctx, e.cfg.Retry, func(ctx context.Context) error {
			var err error
			page, err = e.src.FetchPage(ctx, domainName, tenant, cursor, e.cfg.PageSize)
			return err
		})
		if err != nil {
			return fail(fmt.Errorf("fetching page %d: %w", res.Pages+1, err))
		}
		for _, r := range page.Records {
			if err := w.Write(r); err != nil {
				return fail(err)
			}
		}
		res.Pages++
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return fail(errors.New("source returned the same cursor twice"))
		}
		cursor = page.NextCursor
	}
	if err := w.Close(); err != nil {
		return fail(err)
	}

	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return fail(err)
	}
	err = retry.Do(ctx, e.cfg.Retry, func(ctx context.Context) error {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return retry.Permanent(err)
		}
		return e.sink.Put(ctx, res.Key, f, size, "application/gzip")
	})
	if err != nil {
		return fail(fmt.Errorf("uploading: %w", err))
	}

	res.Rows = w.Rows()
	res.Bytes = size
	res.SHA256 = hex.EncodeToString(hash.Sum(nil))
	res.Duration = time.Since(start)
	return res
}

type manifest struct {
	JobID       string          `json:"job_id"`
	GeneratedAt time.Time       `json:"generated_at"`
	Files       []manifestFile  `json:"files"`
	Errors      []manifestError `json:"errors"`
}

type manifestFile struct {
	Tenant string `json:"tenant"`
	Domain string `json:"domain"`
	Key    string `json:"key"`
	Rows   int    `json:"rows"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type manifestError struct {
	Tenant string `json:"tenant"`
	Domain string `json:"domain"`
	Error  string `json:"error"`
}

// writeManifest publishes the list of files last: consumers load a job only
// once its manifest exists, so they never read a half-finished export.
func (e *Exporter) writeManifest(ctx context.Context, job domain.Job, tasks []domain.TaskResult) (string, error) {
	m := manifest{JobID: job.ID, GeneratedAt: e.now(), Files: []manifestFile{}, Errors: []manifestError{}}
	for _, t := range tasks {
		if t.OK() {
			m.Files = append(m.Files, manifestFile{Tenant: t.Tenant, Domain: t.Domain, Key: t.Key, Rows: t.Rows, Bytes: t.Bytes, SHA256: t.SHA256})
		} else {
			m.Errors = append(m.Errors, manifestError{Tenant: t.Tenant, Domain: t.Domain, Error: t.Err})
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s/_manifests/%s.json", e.cfg.Prefix, job.ID)
	err = retry.Do(ctx, e.cfg.Retry, func(ctx context.Context) error {
		return e.sink.Put(ctx, key, bytes.NewReader(data), int64(len(data)), "application/json")
	})
	if err != nil {
		return "", err
	}
	return key, nil
}
