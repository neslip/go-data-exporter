// Command exporter runs one export synchronously, for cron jobs or one-off
// backfills. It exits non-zero unless the job succeeds.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/bootstrap"
	"github.com/neslip/go-data-exporter/internal/config"
	"github.com/neslip/go-data-exporter/internal/domain"
)

func main() {
	tenants := flag.String("tenants", "", "comma-separated tenant IDs (required)")
	domains := flag.String("domains", "", "comma-separated domains (default: all enabled)")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	status, err := run(logger, split(*tenants), split(*domains))
	if err != nil {
		logger.Error("export failed", "err", err)
		os.Exit(1)
	}
	if status != domain.JobSucceeded {
		os.Exit(2)
	}
}

func run(logger *slog.Logger, tenants, domains []string) (domain.JobStatus, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return "", err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	exporter, err := bootstrap.NewExporter(ctx, cfg, logger)
	if err != nil {
		return "", err
	}
	jobs := app.NewJobs(ctx, exporter, cfg.EnabledDomains)
	started, err := jobs.Start(tenants, domains)
	if err != nil {
		return "", err
	}
	jobs.Wait()

	job, err := jobs.Get(started.ID)
	if err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(summary(job), "", "  ")
	if err != nil {
		return "", err
	}
	fmt.Println(string(out))
	return job.Status, nil
}

func summary(j domain.Job) map[string]any {
	tasks := make([]map[string]any, 0, len(j.Tasks))
	for _, t := range j.Tasks {
		tasks = append(tasks, map[string]any{
			"tenant": t.Tenant, "domain": t.Domain, "key": t.Key, "rows": t.Rows,
			"pages": t.Pages, "bytes": t.Bytes, "error": t.Err,
		})
	}
	return map[string]any{
		"id": j.ID, "status": j.Status, "manifest_key": j.ManifestKey,
		"duration": j.FinishedAt.Sub(j.StartedAt).String(), "tasks": tasks,
	}
}

func split(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
