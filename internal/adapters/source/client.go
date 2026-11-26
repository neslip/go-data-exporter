package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/neslip/go-data-exporter/internal/domain"
	"github.com/neslip/go-data-exporter/internal/retry"
)

type HTTPClient struct {
	baseURL string
	http    *http.Client
}

func NewHTTPClient(baseURL string, timeout time.Duration) *HTTPClient {
	return &HTTPClient{baseURL: baseURL, http: &http.Client{Timeout: timeout}}
}

type pageResponse struct {
	Items      []map[string]any `json:"items"`
	NextCursor string           `json:"next_cursor"`
}

// FetchPage returns one page. Network errors, 429 and 5xx are retryable;
// other statuses are marked permanent so the caller does not retry them.
func (c *HTTPClient) FetchPage(ctx context.Context, domainName, tenant, cursor string, limit int) (domain.Page, error) {
	q := url.Values{"tenant": {tenant}, "limit": {strconv.Itoa(limit)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	endpoint := c.baseURL + "/v1/" + url.PathEscape(domainName) + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return domain.Page{}, retry.Permanent(err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return domain.Page{}, fmt.Errorf("source: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		_, _ = io.Copy(io.Discard, resp.Body)
		return domain.Page{}, fmt.Errorf("source: status %d", resp.StatusCode)
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return domain.Page{}, retry.Permanent(fmt.Errorf("source: status %d: %s", resp.StatusCode, body))
	}

	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	var page pageResponse
	if err := dec.Decode(&page); err != nil {
		return domain.Page{}, fmt.Errorf("source: decoding page: %w", err)
	}

	records := make([]domain.Record, len(page.Items))
	for i, item := range page.Items {
		records[i] = domain.Record(item)
	}
	return domain.Page{Records: records, NextCursor: page.NextCursor}, nil
}
