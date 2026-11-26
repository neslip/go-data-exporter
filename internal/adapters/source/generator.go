// Package source fetches paginated records from the source API. It also
// contains the deterministic generator that backs the simulated API.
package source

import (
	"encoding/base64"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/neslip/go-data-exporter/internal/domain"
)

var ErrInvalidCursor = errors.New("invalid cursor")

// Generator produces stable synthetic data: the same tenant and domain
// always yield the same records, so exports are reproducible in tests.
type Generator struct {
	RowsPerTenant int
}

var (
	baseTime         = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	orderStatuses    = []string{"pending_payment", "paid", "fulfilled", "cancelled"}
	paymentStatuses  = []string{"succeeded", "succeeded", "failed", "refunded"}
	paymentMethods   = []string{"card", "qr", "transfer"}
	shipmentStatuses = []string{"created", "in_transit", "delivered", "returned"}
	deliveryMethods  = []string{"home_delivery", "store_pickup"}
)

// Rows varies the volume per tenant (between 1x and 2x RowsPerTenant) so
// workers finish at different times, like real tenants do.
func (g Generator) Rows(tenant string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(tenant))
	return g.RowsPerTenant + int(h.Sum32()%uint32(g.RowsPerTenant+1))
}

func (g Generator) Page(domainName, tenant, cursor string, limit int) (domain.Page, error) {
	if _, ok := domain.SchemaFor(domainName); !ok {
		return domain.Page{}, fmt.Errorf("unknown domain %q", domainName)
	}
	offset, err := decodeCursor(cursor)
	if err != nil {
		return domain.Page{}, err
	}

	total := g.Rows(tenant)
	end := min(offset+limit, total)
	records := make([]domain.Record, 0, max(end-offset, 0))
	for i := offset; i < end; i++ {
		records = append(records, g.record(domainName, tenant, i))
	}

	next := ""
	if end < total {
		next = encodeCursor(end)
	}
	return domain.Page{Records: records, NextCursor: next}, nil
}

func (g Generator) record(domainName, tenant string, i int) domain.Record {
	createdAt := baseTime.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
	orderID := fmt.Sprintf("ord_%s_%06d", tenant, i)
	switch domainName {
	case "orders":
		return domain.Record{
			"id": orderID, "tenant_id": tenant, "customer_id": fmt.Sprintf("cus_%04d", i%500),
			"status": orderStatuses[i%len(orderStatuses)], "total": (i%40 + 1) * 25000,
			"currency": "PYG", "created_at": createdAt,
		}
	case "payments":
		return domain.Record{
			"id": fmt.Sprintf("pay_%s_%06d", tenant, i), "tenant_id": tenant, "order_id": orderID,
			"status": paymentStatuses[i%len(paymentStatuses)], "amount": (i%40 + 1) * 25000,
			"currency": "PYG", "method": paymentMethods[i%len(paymentMethods)], "created_at": createdAt,
		}
	default:
		return domain.Record{
			"id": fmt.Sprintf("shp_%s_%06d", tenant, i), "tenant_id": tenant, "order_id": orderID,
			"status": shipmentStatuses[i%len(shipmentStatuses)], "delivery_method": deliveryMethods[i%len(deliveryMethods)],
			"created_at": createdAt,
		}
	}
}

// Cursors are opaque to clients; they encode an offset only for simplicity.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(offset)))
}

func decodeCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, ErrInvalidCursor
	}
	n, err := strconv.Atoi(strings.TrimPrefix(string(raw), "o:"))
	if err != nil || n < 0 || !strings.HasPrefix(string(raw), "o:") {
		return 0, ErrInvalidCursor
	}
	return n, nil
}
