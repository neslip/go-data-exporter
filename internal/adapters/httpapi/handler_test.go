package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neslip/go-data-exporter/internal/adapters/httpapi"
	"github.com/neslip/go-data-exporter/internal/adapters/sink"
	"github.com/neslip/go-data-exporter/internal/adapters/source"
	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/domain"
)

type generatorSource struct{ gen source.Generator }

func (g generatorSource) FetchPage(_ context.Context, d, tenant, cursor string, limit int) (domain.Page, error) {
	return g.gen.Page(d, tenant, cursor, limit)
}

func setup(t *testing.T) (*echo.Echo, *app.Jobs) {
	t.Helper()
	exporter := app.NewExporter(generatorSource{source.Generator{RowsPerTenant: 25}}, sink.NewMemory(),
		app.ExporterConfig{Workers: 2, PageSize: 10}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	jobs := app.NewJobs(context.Background(), exporter, []string{"orders", "payments"})
	e := echo.New()
	httpapi.Register(e, jobs)
	return e, jobs
}

func call(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestStartAndPollExport(t *testing.T) {
	e, jobs := setup(t)

	rec := call(e, http.MethodPost, "/exports", `{"tenants":["acme","globex"]}`)
	require.Equal(t, http.StatusAccepted, rec.Code)
	var started httpapi.JobResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &started))
	assert.Equal(t, "running", started.Status)
	assert.Equal(t, "/exports/"+started.ID, rec.Header().Get(echo.HeaderLocation))

	jobs.Wait()

	rec = call(e, http.MethodGet, "/exports/"+started.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var done httpapi.JobResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &done))
	assert.Equal(t, "succeeded", done.Status)
	assert.Len(t, done.Tasks, 4)
	assert.NotNil(t, done.FinishedAt)
	assert.Equal(t, "exports/_manifests/"+started.ID+".json", done.ManifestKey)

	rec = call(e, http.MethodGet, "/exports", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), started.ID)
}

func TestErrors(t *testing.T) {
	e, _ := setup(t)
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"malformed", http.MethodPost, "/exports", `{`, http.StatusBadRequest, "bad_request"},
		{"no tenants", http.MethodPost, "/exports", `{"tenants":[]}`, http.StatusUnprocessableEntity, "invalid_input"},
		{"disabled domain", http.MethodPost, "/exports", `{"tenants":["acme"],"domains":["shipments"]}`, http.StatusUnprocessableEntity, "domain_disabled"},
		{"unknown job", http.MethodGet, "/exports/nope", ``, http.StatusNotFound, "not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := call(e, tt.method, tt.path, tt.body)
			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Contains(t, rec.Body.String(), `"code":"`+tt.wantCode+`"`)
		})
	}
}
