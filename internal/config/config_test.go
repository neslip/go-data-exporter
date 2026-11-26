package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	require.NoError(t, err)
	assert.Equal(t, "local", cfg.Sink)
	assert.Equal(t, 4, cfg.Workers)
	assert.Equal(t, []string{"orders", "payments", "shipments"}, cfg.EnabledDomains)
}

func TestFeatureFlags(t *testing.T) {
	cfg, err := Load(env(map[string]string{"EXPORT_PAYMENTS_ENABLED": "false"}))
	require.NoError(t, err)
	assert.Equal(t, []string{"orders", "shipments"}, cfg.EnabledDomains)

	_, err = Load(env(map[string]string{"EXPORT_ORDERS_ENABLED": "maybe"}))
	assert.Error(t, err)
}

func TestValidation(t *testing.T) {
	cases := []map[string]string{
		{"SINK": "s3"},
		{"SINK": "ftp"},
		{"EXPORT_WORKERS": "0"},
		{"EXPORT_PAGE_SIZE": "abc"},
		{"SOURCE_TIMEOUT": "soon"},
	}
	for _, c := range cases {
		_, err := Load(env(c))
		assert.Error(t, err, "%v", c)
	}

	cfg, err := Load(env(map[string]string{"SINK": "s3", "S3_BUCKET": "datalake"}))
	require.NoError(t, err)
	assert.Equal(t, "datalake", cfg.Bucket)
}
