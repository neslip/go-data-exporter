package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/neslip/go-data-exporter/internal/domain"
)

// Jobs starts exports asynchronously and keeps their state in memory.
type Jobs struct {
	exporter *Exporter
	enabled  map[string]bool
	baseCtx  context.Context
	now      func() time.Time

	mu   sync.RWMutex
	jobs map[string]*domain.Job
	wg   sync.WaitGroup
}

// NewJobs ties running jobs to ctx: cancelling it (on shutdown) cancels them.
func NewJobs(ctx context.Context, exporter *Exporter, enabledDomains []string) *Jobs {
	enabled := make(map[string]bool, len(enabledDomains))
	for _, d := range enabledDomains {
		enabled[d] = true
	}
	return &Jobs{
		exporter: exporter,
		enabled:  enabled,
		baseCtx:  ctx,
		now:      func() time.Time { return time.Now().UTC() },
		jobs:     make(map[string]*domain.Job),
	}
}

func (s *Jobs) Start(tenants, domains []string) (domain.Job, error) {
	if err := s.validate(tenants, domains); err != nil {
		return domain.Job{}, err
	}
	if len(domains) == 0 {
		domains = s.enabledDomains()
	}

	job := &domain.Job{
		ID:        "exp_" + randomHex(6),
		Tenants:   slices.Clone(tenants),
		Domains:   slices.Clone(domains),
		Status:    domain.JobRunning,
		StartedAt: s.now(),
	}
	s.mu.Lock()
	s.jobs[job.ID] = job
	snapshot := job.Clone()
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		report, err := s.exporter.Run(s.baseCtx, snapshot, func(r domain.TaskResult) {
			s.mu.Lock()
			job.Tasks = append(job.Tasks, r)
			s.mu.Unlock()
		})

		s.mu.Lock()
		defer s.mu.Unlock()
		job.Tasks = report.Tasks
		job.ManifestKey = report.ManifestKey
		ctxErr := s.baseCtx.Err()
		var manifestErr error
		if ctxErr == nil {
			manifestErr = err
		}
		job.Finalize(s.now(), ctxErr, manifestErr)
	}()

	return snapshot, nil
}

func (s *Jobs) Get(id string) (domain.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrJobNotFound
	}
	return j.Clone(), nil
}

func (s *Jobs) List() []domain.Job {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j.Clone())
	}
	sort.Slice(out, func(i, k int) bool { return out[i].StartedAt.After(out[k].StartedAt) })
	return out
}

// Wait blocks until every started job has finished.
func (s *Jobs) Wait() { s.wg.Wait() }

func (s *Jobs) validate(tenants, domains []string) error {
	if len(tenants) == 0 {
		return fmt.Errorf("%w: at least one tenant is required", domain.ErrInvalidInput)
	}
	seen := map[string]bool{}
	for _, t := range tenants {
		if !domain.ValidTenant(t) {
			return fmt.Errorf("%w: invalid tenant %q", domain.ErrInvalidInput, t)
		}
		if seen[t] {
			return fmt.Errorf("%w: duplicated tenant %q", domain.ErrInvalidInput, t)
		}
		seen[t] = true
	}
	for _, d := range domains {
		if _, ok := domain.SchemaFor(d); !ok {
			return fmt.Errorf("%w: unknown domain %q", domain.ErrInvalidInput, d)
		}
		if !s.enabled[d] {
			return fmt.Errorf("%w: %s", domain.ErrDomainDisabled, d)
		}
	}
	if len(domains) == 0 && len(s.enabled) == 0 {
		return fmt.Errorf("%w: every domain is disabled", domain.ErrDomainDisabled)
	}
	return nil
}

func (s *Jobs) enabledDomains() []string {
	var out []string
	for _, d := range domain.DomainNames() {
		if s.enabled[d] {
			out = append(out, d)
		}
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
