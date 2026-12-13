// Package updates finds out which stable releases of RuaLens are newer than
// the running one, and how severe their security fixes are. The scheduler
// reads the releases the website publishes every hour and stores them, so
// every process can tell instance administrators. The request carries
// nothing about the instance, not even its version: the comparison happens
// here.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rualens/rualens/core/internal/settings"
)

// FeedURL lists the stable releases with their security fixes, in the v1
// format: fields may be added to it, and an incompatible change would be
// published as v2.json next to it.
const FeedURL = "https://www.rualens.app/releases/v1.json"

// settingsKey holds the last State, as JSON.
const settingsKey = "updates.releases"

const (
	// checkEvery is how often the feed is read.
	checkEvery = time.Hour
	// retryAfter is how long a failed check waits before the next one.
	retryAfter = time.Hour
	// maxFeed bounds the size of the feed.
	maxFeed = 1 << 20
	// maxReleases and maxFixes bound what is kept of it.
	maxReleases = 500
	maxFixes    = 50
	// maxText bounds the text of a security fix, in characters.
	maxText = 1000
)

// The severities of security fixes, from the highest. Unspecified is a fix
// published without one; an unknown word in the feed counts as unspecified.
const (
	SeverityCritical    = "critical"
	SeverityHigh        = "high"
	SeverityMedium      = "medium"
	SeverityLow         = "low"
	SeverityUnspecified = "unspecified"
)

var severities = []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityUnspecified}

// Fix is a security fix of a release.
type Fix struct {
	Severity string `json:"severity"`
	// Text is plain text.
	Text string `json:"text"`
	// URL is the advisory, when there is one.
	URL string `json:"url,omitempty"`
}

// Release is a stable release.
type Release struct {
	Version string `json:"version"`
	// Date is YYYY-MM-DD, or empty.
	Date string `json:"date"`
	// URL is the release's notes, or empty.
	URL string `json:"url"`
	// Severity is the highest severity of the security fixes, nil without
	// any.
	Severity *string `json:"severity"`
	Security []Fix   `json:"security"`
}

// State is the last answer of the feed.
type State struct {
	// Releases are the stable releases, newest first.
	Releases []Release `json:"releases"`
	// ETag and LastModified validate the answer in the next request; the
	// website's hosting sends Last-Modified only.
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
}

// Checker reads the feed when the stored answer is an hour old.
type Checker struct {
	settings *settings.Store
	client   *http.Client
	url      string
	// key is settingsKey outside tests.
	key string

	mu sync.Mutex
	// next is when a check is due again after a failure.
	next time.Time
}

// NewChecker returns a checker that stores its answers in st. url is
// FeedURL outside tests.
func NewChecker(st *settings.Store, client *http.Client, url string) *Checker {
	return &Checker{settings: st, client: client, url: url, key: settingsKey}
}

// Run reads the feed when the stored answer is older than an hour, sending
// the stored ETag and Last-Modified so that an unchanged feed is not
// downloaded again. Several schedulers may run it: they share the stored
// answer.
func (c *Checker) Run(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.next) {
		return nil
	}
	st, err := load(ctx, c.settings, c.key)
	if err != nil {
		return err
	}
	if st != nil && time.Since(st.CheckedAt) < checkEvery {
		return nil
	}
	var prev validators
	if st != nil {
		prev = validators{st.ETag, st.LastModified}
	}
	releases, next, err := c.fetch(ctx, prev)
	if err != nil {
		c.next = time.Now().Add(retryAfter)
		return err
	}
	if releases == nil {
		// Not modified.
		st.CheckedAt = time.Now().UTC()
	} else {
		st = &State{Releases: releases, ETag: next.etag, LastModified: next.lastModified, CheckedAt: time.Now().UTC()}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := c.settings.Set(ctx, c.key, string(b)); err != nil {
		return err
	}
	slog.Debug("checked for new releases", "releases", len(st.Releases), "modified", releases != nil)
	return nil
}

// validators are the ETag and Last-Modified of an answer.
type validators struct{ etag, lastModified string }

// fetch reads the feed. It returns nil releases when the feed has not
// changed since the answer with the validators prev.
func (c *Checker) fetch(ctx context.Context, prev validators) ([]Release, validators, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, validators{}, err
	}
	req.Header.Set("Accept", "application/json")
	// The product only: nothing about the instance.
	req.Header.Set("User-Agent", "RuaLens")
	if prev.etag != "" {
		req.Header.Set("If-None-Match", prev.etag)
	}
	if prev.lastModified != "" {
		req.Header.Set("If-Modified-Since", prev.lastModified)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, validators{}, fmt.Errorf("updates: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && prev != (validators{}):
		return nil, prev, nil
	case resp.StatusCode != http.StatusOK:
		return nil, validators{}, fmt.Errorf("updates: the release feed answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil {
		return nil, validators{}, fmt.Errorf("updates: %w", err)
	}
	if len(body) > maxFeed {
		return nil, validators{}, errors.New("updates: the release feed is too large")
	}
	releases, err := Parse(body)
	if err != nil {
		return nil, validators{}, err
	}
	return releases, validators{resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")}, nil
}

// Parse reads a feed in the v1 format, keeping only what the instance can
// trust: stable versions, links to the RuaLens sites and repository, plain
// texts and known severities. Unknown fields are ignored.
func Parse(body []byte) ([]Release, error) {
	var feed struct {
		Releases []struct {
			Version  string `json:"version"`
			Date     string `json:"date"`
			URL      string `json:"url"`
			Security []struct {
				Severity string `json:"severity"`
				Text     string `json:"text"`
				URL      string `json:"url"`
			} `json:"security"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("updates: the release feed: %w", err)
	}
	out := []Release{}
	for _, r := range feed.Releases {
		if len(out) == maxReleases {
			break
		}
		v, ok := parse(r.Version)
		if !ok || v.pre != "" {
			continue
		}
		rel := Release{Version: "v" + strings.TrimPrefix(r.Version, "v"), URL: trustedURL(r.URL), Security: []Fix{}}
		if dateRe.MatchString(r.Date) {
			rel.Date = r.Date
		}
		for _, f := range r.Security {
			if len(rel.Security) == maxFixes {
				break
			}
			fix := Fix{Severity: severity(f.Severity), Text: plainText(f.Text), URL: trustedURL(f.URL)}
			if fix.Text == "" {
				continue
			}
			rel.Security = append(rel.Security, fix)
			rel.Severity = highest(rel.Severity, fix.Severity)
		}
		out = append(out, rel)
	}
	slices.SortStableFunc(out, func(a, b Release) int { return compare(b.Version, a.Version) })
	return out, nil
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// trustedPrefixes are the links the feed may carry.
var trustedPrefixes = []string{
	"www.rualens.app/",
	"docs.rualens.app/",
	"github.com/rualens/rualens/releases/",
	"github.com/rualens/rualens/security/advisories/",
	"github.com/advisories/",
}

// trustedURL returns s when it is an https link under one of the trusted
// prefixes, or else empty.
func trustedURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return ""
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if strings.Contains(path, "/../") || strings.HasSuffix(path, "/..") {
		return ""
	}
	target := strings.ToLower(u.Host) + path
	for _, p := range trustedPrefixes {
		if strings.HasPrefix(target, p) {
			return u.String()
		}
	}
	return ""
}

// plainText keeps the printable characters of s, on one line, up to maxText
// characters.
func plainText(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.Join(strings.Fields(s), " ") {
		if !unicode.IsPrint(r) {
			continue
		}
		if n == maxText {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func severity(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if slices.Contains(severities, s) {
		return s
	}
	return SeverityUnspecified
}

// highest returns the higher of a severity and another, nil standing for no
// security fix.
func highest(cur *string, s string) *string {
	if cur == nil || slices.Index(severities, s) < slices.Index(severities, *cur) {
		return &s
	}
	return cur
}

// Load returns the last answer of the feed, or nil before the first one.
func Load(ctx context.Context, st *settings.Store) (*State, error) {
	return load(ctx, st, settingsKey)
}

func load(ctx context.Context, st *settings.Store, key string) (*State, error) {
	v, err := st.Get(ctx, key)
	if err != nil || v == "" {
		return nil, err
	}
	var s State
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return nil, fmt.Errorf("updates: stored releases: %w", err)
	}
	return &s, nil
}

// Available returns the releases newer than current, newest first, and the
// highest severity of their security fixes, nil without any.
func Available(current string, releases []Release) ([]Release, *string) {
	out := []Release{}
	var sev *string
	for _, r := range releases {
		if !Newer(current, r.Version) {
			continue
		}
		out = append(out, r)
		if r.Severity != nil {
			sev = highest(sev, *r.Severity)
		}
	}
	return out, sev
}

// Newer reports whether latest, a stable version such as v1.2.3, is newer
// than current, such as 1.2.2 or v1.2.2. A current version that is not a version, such as dev,
// is never older; a pre-release is older than its release.
func Newer(current, latest string) bool {
	l, ok := parse(latest)
	if !ok || l.pre != "" {
		return false
	}
	c, ok := parse(current)
	if !ok {
		return false
	}
	for i := range 3 {
		if l.n[i] != c.n[i] {
			return l.n[i] > c.n[i]
		}
	}
	return c.pre != ""
}

// compare orders two stable versions.
func compare(a, b string) int {
	x, _ := parse(a)
	y, _ := parse(b)
	return slices.Compare(x.n[:], y.n[:])
}

type semver struct {
	n   [3]int
	pre string
}

// parse reads MAJOR.MINOR.PATCH with an optional v before it, as in tags,
// and an optional -pre-release. Release builds carry the version without
// the v.
func parse(v string) (semver, bool) {
	var s semver
	rest := strings.TrimPrefix(v, "v")
	rest, s.pre, _ = strings.Cut(rest, "-")
	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return s, false
		}
		s.n[i] = n
	}
	return s, true
}
