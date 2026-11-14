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

// maxNesting bounds recursion through nested archives and messages.
const maxNesting = 4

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
	if err := extract(name, data, 0, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNoReports
	}
	return out, nil
}

func extract(name string, data []byte, depth int, out *[]Payload) error {
	if depth > maxNesting {
		return fmt.Errorf("dmarc: %s: too deeply nested", name)
	}
	switch {
	case isGzip(data):
		dec, err := gunzip(data)
		if err != nil {
			return fmt.Errorf("dmarc: %s: %w", name, err)
		}
		return extract(strings.TrimSuffix(name, ".gz"), dec, depth+1, out)
	case isZip(data):
		return extractZip(name, data, depth, out)
	case LooksLikeAggregate(data) && !looksLikeEmail(data):
		*out = append(*out, Payload{Kind: KindAggregate, Name: name, Data: data})
		return nil
	case LooksLikeTLSReport(data):
		*out = append(*out, Payload{Kind: KindTLS, Name: name, Data: data})
		return nil
	case looksLikeEmail(data):
		return extractEmail(data, depth, out)
	}
	return nil
}

func extractZip(name string, data []byte, depth int, out *[]Payload) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("dmarc: %s: open zip: %w", name, err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("dmarc: %s: open %s: %w", name, f.Name, err)
		}
		entry, err := readLimited(rc)
		rc.Close()
		if err != nil {
			return fmt.Errorf("dmarc: %s: read %s: %w", name, f.Name, err)
		}
		if err := extract(f.Name, entry, depth+1, out); err != nil {
			return err
		}
	}
	return nil
}

func extractEmail(data []byte, depth int, out *[]Payload) error {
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
		msg.Header.Get("Content-Transfer-Encoding"), msg.Body, depth, out)
}

func walkEntity(contentType, disposition, cte string, body io.Reader, depth int, out *[]Payload) error {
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
				part.Header.Get("Content-Transfer-Encoding"), part, depth, out); err != nil {
				return err
			}
		}
	}

	name := attachmentName(params, disposition)
	if !isCandidate(mediaType, name) {
		return nil
	}
	data, err := readLimited(DecodeTransferEncoding(cte, body))
	if err != nil {
		return fmt.Errorf("dmarc: read attachment %q: %w", name, err)
	}
	return extract(name, data, depth+1, out)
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

func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return readLimited(zr)
}

func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxDecompressedSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDecompressedSize {
		return nil, fmt.Errorf("content exceeds %d bytes", MaxDecompressedSize)
	}
	return data, nil
}
