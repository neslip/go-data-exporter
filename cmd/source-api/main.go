// Command source-api simulates the paginated operational API the exporter
// reads from. FAIL_RATE injects random 503s to exercise retries.
package main

import (
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"

	"github.com/labstack/echo/v4"

	"github.com/neslip/go-data-exporter/internal/adapters/source"
	"github.com/neslip/go-data-exporter/internal/domain"
)

const maxLimit = 1000

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	failRate, _ := strconv.ParseFloat(os.Getenv("FAIL_RATE"), 64)
	rows, err := strconv.Atoi(envOr("ROWS_PER_TENANT", "1200"))
	if err != nil || rows <= 0 {
		rows = 1200
	}
	gen := source.Generator{RowsPerTenant: rows}

	e := echo.New()
	e.HideBanner = true
	e.GET("/healthz", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	e.GET("/v1/:domain", func(c echo.Context) error {
		tenant := c.QueryParam("tenant")
		if !domain.ValidTenant(tenant) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid tenant"})
		}
		limit, err := strconv.Atoi(c.QueryParam("limit"))
		if err != nil || limit <= 0 || limit > maxLimit {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "limit must be between 1 and 1000"})
		}
		if _, ok := domain.SchemaFor(c.Param("domain")); !ok {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "unknown domain"})
		}
		if rand.Float64() < failRate {
			return c.NoContent(http.StatusServiceUnavailable)
		}

		page, err := gen.Page(c.Param("domain"), tenant, c.QueryParam("cursor"), limit)
		if errors.Is(err, source.ErrInvalidCursor) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid cursor"})
		}
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]any{"items": page.Records, "next_cursor": page.NextCursor})
	})

	addr := ":" + envOr("PORT", "8090")
	logger.Info("listening", "addr", addr, "rows_per_tenant", rows, "fail_rate", failRate)
	if err := e.Start(addr); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", "err", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
