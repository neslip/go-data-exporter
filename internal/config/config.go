// Package config reads settings and feature flags from environment variables.
package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neslip/go-data-exporter/internal/domain"
)

type Config struct {
	Port          string
	SourceURL     string
	SourceTimeout time.Duration
	Sink          string // "s3" or "local"
	Bucket        string
	Region        string
	S3Endpoint    string
	LocalDir      string
	Prefix        string
	Workers       int
	PageSize      int
	// EnabledDomains comes from EXPORT_<DOMAIN>_ENABLED flags (default true),
	// so a domain can be switched off without a deploy.
	EnabledDomains []string
}

func Load(getenv func(string) string) (Config, error) {
	get := func(key, fallback string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return fallback
	}

	var err error
	cfg := Config{
		Port:       get("PORT", "8080"),
		SourceURL:  get("SOURCE_URL", "http://localhost:8090"),
		Sink:       get("SINK", "local"),
		Bucket:     getenv("S3_BUCKET"),
		Region:     get("AWS_REGION", "us-east-1"),
		S3Endpoint: getenv("S3_ENDPOINT"),
		LocalDir:   get("LOCAL_DIR", "./out"),
		Prefix:     get("EXPORT_PREFIX", "exports"),
	}
	if cfg.SourceTimeout, err = time.ParseDuration(get("SOURCE_TIMEOUT", "10s")); err != nil {
		return Config{}, fmt.Errorf("SOURCE_TIMEOUT: %w", err)
	}
	if cfg.Workers, err = positiveInt(get("EXPORT_WORKERS", "4")); err != nil {
		return Config{}, fmt.Errorf("EXPORT_WORKERS: %w", err)
	}
	if cfg.PageSize, err = positiveInt(get("EXPORT_PAGE_SIZE", "500")); err != nil {
		return Config{}, fmt.Errorf("EXPORT_PAGE_SIZE: %w", err)
	}

	switch cfg.Sink {
	case "local":
	case "s3":
		if cfg.Bucket == "" {
			return Config{}, fmt.Errorf("S3_BUCKET is required when SINK=s3")
		}
	default:
		return Config{}, fmt.Errorf("SINK must be s3 or local, got %q", cfg.Sink)
	}

	for _, d := range domain.DomainNames() {
		key := "EXPORT_" + strings.ToUpper(d) + "_ENABLED"
		on, err := strconv.ParseBool(get(key, "true"))
		if err != nil {
			return Config{}, fmt.Errorf("%s: %w", key, err)
		}
		if on {
			cfg.EnabledDomains = append(cfg.EnabledDomains, d)
		}
	}
	return cfg, nil
}

func positiveInt(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, fmt.Errorf("must be positive, got %d", n)
	}
	return n, nil
}
