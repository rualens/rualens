// Package updates finds out whether a newer stable release of RuaLens
// exists. It asks GitHub for the latest release once a day and stores the
// answer, so every process can tell instance administrators. The request
// carries nothing about the instance, not even its version.
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rualens/rualens/core/internal/settings"
)

// LatestURL is the GitHub API endpoint of the latest stable release; drafts
// and pre-releases are never "latest".
const LatestURL = "https://api.github.com/repos/rualens/rualens/releases/latest"

// settingsKey holds the last Release found, as JSON.
const settingsKey = "updates.latest"

const (
	// checkEvery is how often GitHub is asked.
	checkEvery = 24 * time.Hour
	// retryAfter is how long a failed check waits before the next one.
	retryAfter = time.Hour
)

// Release is the latest stable release.
type Release struct {
	Version   string    `json:"version"`
	URL       string    `json:"url"`
	CheckedAt time.Time `json:"checked_at"`
}

// Checker asks GitHub for the latest release when the stored answer is a day
// old.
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
// LatestURL outside tests.
func NewChecker(st *settings.Store, client *http.Client, url string) *Checker {
	return &Checker{settings: st, client: client, url: url, key: settingsKey}
}

// Run checks for a new release when the stored answer is older than a day.
// Several schedulers may run it: they share the stored answer.
func (c *Checker) Run(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.next) {
		return nil
	}
	if r, err := latest(ctx, c.settings, c.key); err != nil {
		return err
	} else if r != nil && time.Since(r.CheckedAt) < checkEvery {
		return nil
	}
	r, err := c.fetch(ctx)
	if err != nil {
		c.next = time.Now().Add(retryAfter)
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := c.settings.Set(ctx, c.key, string(b)); err != nil {
		return err
	}
	slog.Debug("checked for a new release", "latest", r.Version)
	return nil
}

func (c *Checker) fetch(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	// GitHub requires a user agent; it names the product only.
	req.Header.Set("User-Agent", "RuaLens")
	resp, err := c.client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("updates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("updates: GitHub answered %s", resp.Status)
	}
	var body struct {
		TagName    string `json:"tag_name"`
		HTMLURL    string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("updates: %w", err)
	}
	if _, ok := parse(body.TagName); !ok || body.Draft || body.Prerelease {
		return Release{}, fmt.Errorf("updates: the latest release %q is not a stable version", body.TagName)
	}
	if !strings.HasPrefix(body.HTMLURL, "https://github.com/") {
		return Release{}, fmt.Errorf("updates: unexpected release URL %q", body.HTMLURL)
	}
	return Release{Version: body.TagName, URL: body.HTMLURL, CheckedAt: time.Now().UTC()}, nil
}

// Latest returns the last release found, or nil when none was.
func Latest(ctx context.Context, st *settings.Store) (*Release, error) {
	return latest(ctx, st, settingsKey)
}

func latest(ctx context.Context, st *settings.Store, key string) (*Release, error) {
	v, err := st.Get(ctx, key)
	if err != nil || v == "" {
		return nil, err
	}
	var r Release
	if err := json.Unmarshal([]byte(v), &r); err != nil {
		return nil, fmt.Errorf("updates: stored release: %w", err)
	}
	return &r, nil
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
