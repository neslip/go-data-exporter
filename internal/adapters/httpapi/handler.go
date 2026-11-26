// Package httpapi exposes export jobs over HTTP with Echo.
package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/neslip/go-data-exporter/internal/app"
	"github.com/neslip/go-data-exporter/internal/domain"
)

func Register(e *echo.Echo, jobs *app.Jobs) {
	h := &handler{jobs: jobs}
	e.GET("/healthz", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	e.POST("/exports", h.start)
	e.GET("/exports", h.list)
	e.GET("/exports/:id", h.get)
}

type handler struct {
	jobs *app.Jobs
}

type startRequest struct {
	Tenants []string `json:"tenants"`
	Domains []string `json:"domains"`
}

type JobResponse struct {
	ID          string         `json:"id"`
	Status      string         `json:"status"`
	Tenants     []string       `json:"tenants"`
	Domains     []string       `json:"domains"`
	StartedAt   time.Time      `json:"started_at"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
	ManifestKey string         `json:"manifest_key,omitempty"`
	Error       string         `json:"error,omitempty"`
	Tasks       []TaskResponse `json:"tasks"`
}

type TaskResponse struct {
	Tenant     string `json:"tenant"`
	Domain     string `json:"domain"`
	Key        string `json:"key,omitempty"`
	Rows       int    `json:"rows"`
	Pages      int    `json:"pages"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *handler) start(c echo.Context) error {
	var req startRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, errorResponse{Error: errorBody{Code: "bad_request", Message: "malformed JSON body"}})
	}
	job, err := h.jobs.Start(req.Tenants, req.Domains)
	if err != nil {
		return writeError(c, err)
	}
	c.Response().Header().Set(echo.HeaderLocation, "/exports/"+job.ID)
	return c.JSON(http.StatusAccepted, toResponse(job))
}

func (h *handler) get(c echo.Context) error {
	job, err := h.jobs.Get(c.Param("id"))
	if err != nil {
		return writeError(c, err)
	}
	return c.JSON(http.StatusOK, toResponse(job))
}

func (h *handler) list(c echo.Context) error {
	jobs := h.jobs.List()
	out := make([]JobResponse, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, toResponse(j))
	}
	return c.JSON(http.StatusOK, out)
}

func toResponse(j domain.Job) JobResponse {
	tasks := make([]TaskResponse, 0, len(j.Tasks))
	for _, t := range j.Tasks {
		tasks = append(tasks, TaskResponse{
			Tenant: t.Tenant, Domain: t.Domain, Key: t.Key, Rows: t.Rows, Pages: t.Pages,
			Bytes: t.Bytes, SHA256: t.SHA256, DurationMS: t.Duration.Milliseconds(), Error: t.Err,
		})
	}
	resp := JobResponse{
		ID:          j.ID,
		Status:      string(j.Status),
		Tenants:     j.Tenants,
		Domains:     j.Domains,
		StartedAt:   j.StartedAt,
		ManifestKey: j.ManifestKey,
		Error:       j.Error,
		Tasks:       tasks,
	}
	if !j.FinishedAt.IsZero() {
		finished := j.FinishedAt
		resp.FinishedAt = &finished
	}
	return resp
}

func writeError(c echo.Context, err error) error {
	var status int
	var code string
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		status, code = http.StatusUnprocessableEntity, "invalid_input"
	case errors.Is(err, domain.ErrDomainDisabled):
		status, code = http.StatusUnprocessableEntity, "domain_disabled"
	case errors.Is(err, domain.ErrJobNotFound):
		status, code = http.StatusNotFound, "not_found"
	default:
		c.Logger().Error(err)
		return c.JSON(http.StatusInternalServerError, errorResponse{Error: errorBody{Code: "internal", Message: "internal error"}})
	}
	return c.JSON(status, errorResponse{Error: errorBody{Code: code, Message: err.Error()}})
}
