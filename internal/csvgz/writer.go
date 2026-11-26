// Package csvgz streams records as gzip-compressed CSV with a fixed header.
package csvgz

import (
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/neslip/go-data-exporter/internal/domain"
)

type Writer struct {
	gz      *gzip.Writer
	csv     *csv.Writer
	columns []string
	row     []string
	rows    int
}

func NewWriter(w io.Writer, columns []string) (*Writer, error) {
	gz := gzip.NewWriter(w)
	cw := csv.NewWriter(gz)
	if err := cw.Write(columns); err != nil {
		return nil, err
	}
	return &Writer{gz: gz, csv: cw, columns: columns, row: make([]string, len(columns))}, nil
}

func (w *Writer) Write(r domain.Record) error {
	for i, col := range w.columns {
		w.row[i] = format(r[col])
	}
	if err := w.csv.Write(w.row); err != nil {
		return err
	}
	w.rows++
	return nil
}

// Rows returns the number of data rows written, excluding the header.
func (w *Writer) Rows() int { return w.rows }

// Close flushes the CSV buffer and finalizes the gzip stream. It does not
// close the underlying writer.
func (w *Writer) Close() error {
	w.csv.Flush()
	if err := w.csv.Error(); err != nil {
		return err
	}
	return w.gz.Close()
}

func format(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		return strconv.FormatBool(v)
	case time.Time:
		return v.UTC().Format(time.RFC3339)
	default:
		return fmt.Sprint(v)
	}
}
