package api

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// wantsCSV reports whether a list endpoint is asked for CSV (format=csv)
// instead of JSON.
func wantsCSV(r *http.Request) bool {
	return r.URL.Query().Get("format") == "csv"
}

// csvFile streams rows as a CSV download. Rows are written as they come, so a
// failure after the first row can no longer change the response status:
// abort aborts the connection instead, and the client sees a failed download
// rather than a truncated file.
type csvFile struct {
	w   *csv.Writer
	r   *http.Request
	n   int
	err error
}

// csvFlushEvery is how many rows are buffered before they are sent.
const csvFlushEvery = 500

// newCSVFile starts a CSV download named rualens-<kind>-<from>-<to>.csv with
// the given header row.
func newCSVFile(w http.ResponseWriter, r *http.Request, kind string, f filters, header ...string) *csvFile {
	name := fmt.Sprintf("rualens-%s-%s-%s.csv", kind, f.From.Format(dateLayout), f.To.Format(dateLayout))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	c := &csvFile{w: csv.NewWriter(w), r: r}
	c.row(header...)
	return c
}

// row writes one row; cells are escaped with csvCell.
func (c *csvFile) row(cells ...string) {
	if c.err != nil {
		return
	}
	for i, v := range cells {
		cells[i] = csvCell(v)
	}
	if c.err = c.w.Write(cells); c.err != nil {
		return
	}
	if c.n++; c.n%csvFlushEvery == 0 {
		c.w.Flush()
		c.err = c.w.Error()
	}
}

// close flushes the file, or aborts the response when err or a write failed.
func (c *csvFile) close(err error) {
	if err == nil {
		c.w.Flush()
		err = c.w.Error()
	}
	if err == nil {
		err = c.err
	}
	if err != nil {
		slog.Error("csv export failed", "path", c.r.URL.Path, "request_id", middleware.GetReqID(c.r.Context()),
			"rows", c.n, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// csvCell neutralizes values a spreadsheet would run as a formula, by
// prefixing them with a quote (OWASP CSV injection guidance).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func csvTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func csvInt(n int64) string { return strconv.FormatInt(n, 10) }

func csvBool(b bool) string { return strconv.FormatBool(b) }

// csvRate is part/total as a percentage with one decimal, empty without total.
func csvRate(part, total int64) string {
	if total == 0 {
		return ""
	}
	return strconv.FormatFloat(float64(part)*100/float64(total), 'f', 1, 64)
}
