// Package bootstrap wires adapters from configuration. It is shared by the
// HTTP API and the CLI so both behave identically.
package bootstrap

import (
	"context"
	"log/slog"

	"github.com/neslip/go-data-exporter/internal/adapters/sink"
	"github.com/neslip/go-data-exporter/internal/adapters/source"
	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/config"
)

func NewExporter(ctx context.Context, cfg config.Config, logger *slog.Logger) (*app.Exporter, error) {
	var snk app.Sink
	switch cfg.Sink {
	case "s3":
		s3, err := sink.NewS3(ctx, sink.S3Options{Bucket: cfg.Bucket, Region: cfg.Region, Endpoint: cfg.S3Endpoint})
		if err != nil {
			return nil, err
		}
		snk = s3
	default:
		snk = sink.Local{Dir: cfg.LocalDir}
	}

	src := source.NewHTTPClient(cfg.SourceURL, cfg.SourceTimeout)
	return app.NewExporter(src, snk, app.ExporterConfig{
		Workers:  cfg.Workers,
		PageSize: cfg.PageSize,
		Prefix:   cfg.Prefix,
	}, logger), nil
}
