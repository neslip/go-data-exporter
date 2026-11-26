// Package domain defines export schemas, jobs and their results.
package domain

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"time"
)

// Schema fixes the column order of a domain's CSV. Columns missing from a
// record are written empty; extra fields are dropped.
type Schema struct {
	Name    string
	Columns []string
}

var schemas = map[string]Schema{
	"orders": {
		Name:    "orders",
		Columns: []string{"id", "tenant_id", "customer_id", "status", "total", "currency", "created_at"},
	},
	"payments": {
		Name:    "payments",
		Columns: []string{"id", "tenant_id", "order_id", "status", "amount", "currency", "method", "created_at"},
	},
	"shipments": {
		Name:    "shipments",
		Columns: []string{"id", "tenant_id", "order_id", "status", "delivery_method", "created_at"},
	},
}

func SchemaFor(name string) (Schema, bool) {
	s, ok := schemas[name]
	return s, ok
}

func DomainNames() []string {
	names := make([]string, 0, len(schemas))
	for n := range schemas {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// tenantPattern keeps tenant IDs safe to embed in object keys and paths.
var tenantPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func ValidTenant(t string) bool { return tenantPattern.MatchString(t) }

type Record map[string]any

type Page struct {
	Records    []Record
	NextCursor string
}

var (
	ErrInvalidInput   = errors.New("invalid input")
	ErrDomainDisabled = errors.New("domain disabled by feature flag")
	ErrJobNotFound    = errors.New("job not found")
)

type JobStatus string

const (
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobPartial   JobStatus = "partial"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

type TaskResult struct {
	Tenant   string
	Domain   string
	Key      string
	Rows     int
	Pages    int
	Bytes    int64
	SHA256   string
	Duration time.Duration
	Err      string
}

func (r TaskResult) OK() bool { return r.Err == "" }

type Job struct {
	ID          string
	Tenants     []string
	Domains     []string
	Status      JobStatus
	StartedAt   time.Time
	FinishedAt  time.Time
	ManifestKey string
	Error       string
	Tasks       []TaskResult
}

// Finalize derives the final status from task results. Cancellation wins
// over everything; a missing manifest makes the export unusable for
// consumers, so it fails the job.
func (j *Job) Finalize(now time.Time, ctxErr, manifestErr error) {
	j.FinishedAt = now
	failed := 0
	for _, t := range j.Tasks {
		if !t.OK() {
			failed++
		}
	}
	expected := len(j.Tenants) * len(j.Domains)

	switch {
	case errors.Is(ctxErr, context.Canceled) || errors.Is(ctxErr, context.DeadlineExceeded):
		j.Status = JobCancelled
		j.Error = ctxErr.Error()
	case manifestErr != nil:
		j.Status = JobFailed
		j.Error = "manifest: " + manifestErr.Error()
	case failed == 0 && len(j.Tasks) == expected:
		j.Status = JobSucceeded
	case failed == len(j.Tasks):
		j.Status = JobFailed
	default:
		j.Status = JobPartial
	}
}

func (j Job) Clone() Job {
	out := j
	out.Tenants = append([]string(nil), j.Tenants...)
	out.Domains = append([]string(nil), j.Domains...)
	out.Tasks = append([]TaskResult(nil), j.Tasks...)
	return out
}
