package dmarc

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"path"
	"strings"
)

// MaxDecompressedSize bounds how much data a single attachment may expand
// to, protecting against compression bombs.
const MaxDecompressedSize = 64 << 20

// MaxExtractedSize bounds how much data a single input may expand to in
// all, across its archive entries, attachments and nesting levels.
const MaxExtractedSize = 128 << 20

// maxEntries bounds how many archive entries and attachments a single input
// may contain.
const maxEntries = 1000

// maxNesting bounds recursion through nested archives and messages.
const maxNesting = 4

// budget is what remains of the limits of one input while it is extracted.
type budget struct {
	bytes   int64
	entries int
}

// entry counts one more archive entry or attachment.
func (b *budget) entry() error {
	if b.entries++; b.entries > maxEntries {
		return fmt.Errorf("more than %d archive entries or attachments", maxEntries)
	}
	return nil
}

// PayloadKind identifies the kind of report found in an input.
type PayloadKind int

const (
	KindAggregate PayloadKind = iota + 1
	KindForensic
	// KindTLS is an SMTP TLS report (RFC 8460).
	KindTLS
)

// Payload is a single report extracted from an input.
type Payload struct {
	Kind PayloadKind
	// Name is the attachment or archive entry name, if known.
	Name string
	// Data holds the aggregate report XML, the full ARF message for
	// forensic reports, or the TLS report JSON.
	Data []byte
}

// ErrNoReports is returned when an input does not contain any DMARC report.
var ErrNoReports = errors.New("dmarc: no reports found")

// Extract finds all DMARC and TLS reports contained in data, which may be a
// raw XML or JSON document, a gzip or zip archive, or an RFC 5322 email
// carrying any of these as attachments (or a failure report).
func Extract(name string, data []byte) ([]Payload, error) {
	var out []Payload
	b := &budget{bytes: MaxExtractedSize}
	if err := extract(name, data, 0, b, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNoReports
	}
	return out, nil
}

func extract(name string, data []byte, depth int, b *budget, out *[]Payload) error {
	if depth > maxNesting {
		return fmt.Errorf("dmarc: %s: too deeply nested", name)
	}
	switch {
	case isGzip(data):
		dec, err := gunzip(data, b)
		if err != nil {
			return fmt.Errorf("dmarc: %s: %w", name, err)
		}
		return extract(strings.TrimSuffix(name, ".gz"), dec, depth+1, b, out)
	case isZip(data):
		return extractZip(name, data, depth, b, out)
	case LooksLikeAggregate(data) && !looksLikeEmail(data):
		*out = append(*out, Payload{Kind: KindAggregate, Name: name, Data: data})
		return nil
	case LooksLikeTLSReport(data):
		*out = append(*out, Payload{Kind: KindTLS, Name: name, Data: data})
		return nil
	case looksLikeEmail(data):
		return extractEmail(data, depth, b, out)
	}
	return nil
}

func extractZip(name string, data []byte, depth int, b *budget, out *[]Payload) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("dmarc: %s: open zip: %w", name, err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if err := b.entry(); err != nil {
			return fmt.Errorf("dmarc: %s: %w", name, err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("dmarc: %s: open %s: %w", name, f.Name, err)
		}
		entry, err := readLimited(rc, b)
		rc.Close()
		if err != nil {
			return fmt.Errorf("dmarc: %s: read %s: %w", name, f.Name, err)
		}
		if err := extract(f.Name, entry, depth+1, b, out); err != nil {
			return err
		}
	}
	return nil
}

func extractEmail(data []byte, depth int, b *budget, out *[]Payload) error {
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil // not an email after all; nothing to extract
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		mediaType = "text/plain"
	}
	if mediaType == "multipart/report" && strings.EqualFold(params["report-type"], "feedback-report") {
		*out = append(*out, Payload{Kind: KindForensic, Name: msg.Header.Get("Subject"), Data: data})
		return nil
	}
	return walkEntity(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Disposition"),
		msg.Header.Get("Content-Transfer-Encoding"), msg.Body, depth, b, out)
}

func walkEntity(contentType, disposition, cte string, body io.Reader, depth int, b *budget, out *[]Payload) error {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = "application/octet-stream"
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("dmarc: read mime part: %w", err)
			}
			if err := walkEntity(part.Header.Get("Content-Type"), part.Header.Get("Content-Disposition"),
				part.Header.Get("Content-Transfer-Encoding"), part, depth, b, out); err != nil {
				return err
			}
		}
	}

	name := attachmentName(params, disposition)
	if !isCandidate(mediaType, name) {
		return nil
	}
	if err := b.entry(); err != nil {
		return fmt.Errorf("dmarc: %w", err)
	}
	data, err := readLimited(DecodeTransferEncoding(cte, body), b)
	if err != nil {
		return fmt.Errorf("dmarc: read attachment %q: %w", name, err)
	}
	return extract(name, data, depth+1, b, out)
}

// isCandidate reports whether a MIME entity may contain a report.
func isCandidate(mediaType, name string) bool {
	switch mediaType {
	case "application/gzip", "application/x-gzip", "application/zip", "application/x-zip-compressed",
		"application/x-zip", "application/xml", "text/xml", "message/rfc822",
		"application/tlsrpt+gzip", "application/tlsrpt+json", "application/json":
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".xml", ".gz", ".zip", ".gzip", ".json":
		return true
	}
	return false
}

func attachmentName(ctParams map[string]string, disposition string) string {
	if _, p, err := mime.ParseMediaType(disposition); err == nil && p["filename"] != "" {
		return p["filename"]
	}
	return ctParams["name"]
}

// DecodeTransferEncoding wraps r to undo the given Content-Transfer-Encoding.
func DecodeTransferEncoding(cte string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &newlineStripper{r: r})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// newlineStripper drops CR, LF and spaces so base64 bodies with line breaks
// (or trailing whitespace from sloppy encoders) decode cleanly.
type newlineStripper struct{ r io.Reader }

func (s *newlineStripper) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	j := 0
	for _, b := range p[:n] {
		if b != '\r' && b != '\n' && b != ' ' && b != '\t' {
			p[j] = b
			j++
		}
	}
	return j, err
}

func isGzip(b []byte) bool { return len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b }

func isZip(b []byte) bool { return len(b) >= 4 && bytes.Equal(b[:4], []byte("PK\x03\x04")) }

func looksLikeEmail(b []byte) bool {
	head := b
	if len(head) > 8192 {
		head = head[:8192]
	}
	trimmed := bytes.TrimLeft(head, " \t\r\n\xef\xbb\xbf")
	if bytes.HasPrefix(trimmed, []byte("<")) {
		return false
	}
	lower := bytes.ToLower(head)
	return bytes.Contains(lower, []byte("content-type:")) &&
		(bytes.Contains(lower, []byte("\nfrom:")) || bytes.HasPrefix(lower, []byte("from:")) ||
			bytes.Contains(lower, []byte("mime-version:")))
}

func gunzip(data []byte, b *budget) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return readLimited(zr, b)
}

// readLimited reads r up to MaxDecompressedSize and what remains of the
// budget, and takes what it read from the budget.
func readLimited(r io.Reader, b *budget) ([]byte, error) {
	limit := min(int64(MaxDecompressedSize), b.bytes)
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		if limit < MaxDecompressedSize {
			return nil, fmt.Errorf("the input expands to more than %d bytes", MaxExtractedSize)
		}
		return nil, fmt.Errorf("content exceeds %d bytes", MaxDecompressedSize)
	}
	b.bytes -= int64(len(data))
	return data, nil
}
