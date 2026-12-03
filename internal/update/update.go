// Package update looks up the latest Netward release on GitHub when the
// user enabled it (off by default, N-04 / T-34). It never installs anything:
// a container that updates itself would need the Docker socket.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// URL is fixed: the release feed of this project and nothing else.
const URL = "https://api.github.com/repos/Pyzyi/Netward/releases?per_page=15"

const releasePrefix = "https://github.com/Pyzyi/Netward/releases/"

// Status is shown in the settings and the app shell.
type Status struct {
	Enabled   bool   `json:"enabled"`
	Current   string `json:"current"`
	Latest    string `json:"latest,omitempty"` // "0.2.0"
	URL       string `json:"url,omitempty"`    // release notes
	Available bool   `json:"available"`
	// Security is set when one of the newer releases is a security update.
	Security  bool      `json:"security,omitempty"`
	Releases  []Release `json:"releases,omitempty"` // newer than Current, newest first
	CheckedAt int64     `json:"checkedAt,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Release is one published version with its notes (Markdown as written in
// docs/releases; the web interface renders it without HTML).
type Release struct {
	Version  string `json:"version"`
	URL      string `json:"url"`
	Date     int64  `json:"date,omitempty"` // Unix ms
	Notes    string `json:"notes,omitempty"`
	Security bool   `json:"security,omitempty"`
}

const (
	maxReleases = 10
	maxNotes    = 12 << 10
)

// Checker asks GitHub once a day while enabled.
type Checker struct {
	client  *http.Client
	url     string
	current string

	mu       sync.Mutex
	status   Status
	trigger  chan struct{}
	onChange func(Status)
}

// OnChange registers fn, called after every check with the new status
// (outside the lock). Register it before Run starts.
func (c *Checker) OnChange(fn func(Status)) { c.onChange = fn }

// New creates a disabled checker; client must be an egress client.
func New(client *http.Client, current string) *Checker {
	return &Checker{client: client, url: URL, current: current,
		status: Status{Current: current}, trigger: make(chan struct{}, 1)}
}

// Configure switches the check on or off; switching on checks right away.
func (c *Checker) Configure(enabled bool) {
	c.mu.Lock()
	was := c.status.Enabled
	c.status.Enabled = enabled
	if !enabled {
		c.status = Status{Current: c.current}
	}
	st, fn := c.status, c.onChange
	c.mu.Unlock()
	if fn != nil && was != enabled {
		fn(st)
	}
	if enabled && !was {
		select {
		case c.trigger <- struct{}{}:
		default:
		}
	}
}

// Status returns the last result.
func (c *Checker) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Run checks daily while enabled until ctx ends.
func (c *Checker) Run(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.trigger:
		}
		if c.Status().Enabled {
			c.Check(ctx)
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(24 * time.Hour)
	}
}

var tagRe = regexp.MustCompile(`^v?([0-9]{1,4})\.([0-9]{1,4})\.([0-9]{1,4})$`)

// Check asks GitHub now.
func (c *Checker) Check(ctx context.Context) {
	rels, err := c.fetch(ctx)
	c.mu.Lock()
	if !c.status.Enabled {
		c.mu.Unlock()
		return
	}
	c.status.CheckedAt = time.Now().UnixMilli()
	if err != nil {
		c.status.Error = err.Error()
	} else {
		c.status.Error = ""
		latest := rels[0]
		c.status.Latest, c.status.URL = latest.Version, latest.URL
		c.status.Available = Newer(latest.Version, c.current)
		c.status.Releases, c.status.Security = nil, false
		for _, r := range rels {
			if !Newer(r.Version, c.current) || len(c.status.Releases) == maxReleases {
				break
			}
			c.status.Releases = append(c.status.Releases, r)
			c.status.Security = c.status.Security || r.Security
		}
	}
	st := c.status
	fn := c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(st)
	}
}

var errResponse = errors.New("unexpected response")

// fetch returns the published releases, newest version first. Drafts,
// pre-releases and entries with an unexpected tag or link are left out.
func (c *Checker) fetch(ctx context.Context) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Netward")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d", errResponse, resp.StatusCode)
	}
	var list []struct {
		Tag        string    `json:"tag_name"`
		Page       string    `json:"html_url"`
		Body       string    `json:"body"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
		Published  time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&list); err != nil {
		return nil, errResponse
	}
	var out []Release
	for _, r := range list {
		m := tagRe.FindStringSubmatch(r.Tag)
		if r.Draft || r.Prerelease || m == nil || !strings.HasPrefix(r.Page, releasePrefix) || len(r.Page) > 200 {
			continue
		}
		rel := Release{Version: m[1] + "." + m[2] + "." + m[3], URL: r.Page, Notes: clip(r.Body, maxNotes), Security: isSecurity(r.Body)}
		if !r.Published.IsZero() {
			rel.Date = r.Published.UnixMilli()
		}
		out = append(out, rel)
	}
	if len(out) == 0 {
		return nil, errResponse
	}
	sort.SliceStable(out, func(i, j int) bool { return Newer(out[i].Version, out[j].Version) })
	return out, nil
}

// isSecurity reads the first heading of the notes: security releases are
// titled "Netward x.y.z – Security update".
func isSecurity(body string) bool {
	head, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	head = strings.ToLower(head)
	return strings.Contains(head, "security") || strings.Contains(head, "sicherheit")
}

// clip shortens s to at most n bytes without splitting a character.
func clip(s string, n int) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\r\n", "\n"), "")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "\n…"
}

// Newer reports whether release a is newer than the running version b.
// Development builds ("dev", "edge", "main") are never told to update.
func Newer(a, b string) bool {
	pa, okA := parse(a)
	pb, okB := parse(b)
	if !okA || !okB {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	m := tagRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return out, false
	}
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out, true
}
