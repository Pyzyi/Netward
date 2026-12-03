package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false},
		{"0.10.0", "0.9.3", true}, {"1.0.0", "v0.9.0", true}, {"0.2.0", "dev", false}, {"0.2.0", "edge", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func checker(t *testing.T, body string, status int) *Checker {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credentials sent")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.Client(), "0.1.0")
	c.url = srv.URL
	c.Configure(true)
	return c
}

func TestCheck(t *testing.T) {
	c := checker(t, `[
		{"tag_name":"v0.3.0-rc1","prerelease":true,"html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.3.0-rc1"},
		{"tag_name":"v0.2.1","draft":true,"html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.2.1"},
		{"tag_name":"v0.1.1","html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.1.1","body":"## Netward 0.1.1 – Security update\r\n\nfix","published_at":"2026-11-02T10:00:00Z"},
		{"tag_name":"v0.2.0","html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.2.0","body":"<script>"},
		{"tag_name":"v0.1.0","html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.1.0","body":"## Security update"},
		{"tag_name":"v0.0.9","html_url":"https://evil.example/x"}
	]`, 200)
	var seen []Status
	c.OnChange(func(st Status) { seen = append(seen, st) })
	c.Check(context.Background())
	st := c.Status()
	if !st.Available || st.Latest != "0.2.0" || st.URL != "https://github.com/Pyzyi/Netward/releases/tag/v0.2.0" || st.Error != "" {
		t.Fatalf("unexpected %+v", st)
	}
	if len(st.Releases) != 2 || st.Releases[0].Version != "0.2.0" || st.Releases[1].Version != "0.1.1" || !st.Security {
		t.Fatalf("releases %+v", st.Releases)
	}
	if r := st.Releases[1]; !r.Security || r.Notes != "## Netward 0.1.1 – Security update\n\nfix" || r.Date != 1793613600000 {
		t.Fatalf("release %+v", r)
	}
	if st.Releases[0].Security || st.Releases[0].Notes != "<script>" {
		t.Fatalf("release %+v", st.Releases[0])
	}
	if len(seen) != 1 || seen[0].Latest != "0.2.0" {
		t.Fatalf("OnChange %+v", seen)
	}
	c.Configure(false)
	if st := c.Status(); st.Enabled || st.Latest != "" {
		t.Fatalf("disabling keeps state: %+v", st)
	}
}

func TestCheckRejectsForeignLinks(t *testing.T) {
	for _, body := range []string{
		`[{"tag_name":"v0.2.0","html_url":"https://evil.example/releases/v0.2.0"}]`,
		`[{"tag_name":"v0.2.0; rm -rf","html_url":"https://github.com/Pyzyi/Netward/releases/tag/x"}]`,
		`[]`,
		`{"tag_name":"v0.2.0","html_url":"https://github.com/Pyzyi/Netward/releases/tag/v0.2.0"}`,
		`not json`,
	} {
		c := checker(t, body, 200)
		c.Check(context.Background())
		if st := c.Status(); st.Available || st.URL != "" || st.Error == "" {
			t.Fatalf("accepted %s: %+v", body, st)
		}
	}
	c := checker(t, `[]`, 404)
	c.Check(context.Background())
	if st := c.Status(); st.Error == "" {
		t.Fatal("404 not reported")
	}
}

func TestClip(t *testing.T) {
	if got := clip("aäb", 2); got != "a\n…" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip("abc", 3); got != "abc" {
		t.Fatalf("clip = %q", got)
	}
}
