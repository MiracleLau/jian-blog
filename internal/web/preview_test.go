package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestSignedPreview(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "秘密草稿",
		"path": "/secret-draft", "markdown": "还没发布", "status": "draft",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}
	id := idFromLocation(t, resp.Header.Get("Location"))

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	body := readBody(t, resp)
	match := regexp.MustCompile(`href="(/preview/\d+\?[^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("preview link missing: %s", body[:min(len(body), 500)])
	}
	link := strings.ReplaceAll(match[1], "&amp;", "&")
	resp = e.request(t, http.MethodGet, link, nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "秘密草稿") {
		t.Fatalf("signed preview = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("robots header = %q", got)
	}

	// Tampered signature and expired date are rejected.
	bad := strings.Replace(link, "sig=", "sig=0", 1)
	resp = e.request(t, http.MethodGet, bad, nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("tampered preview = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, fmt.Sprintf("/preview/%d?expires=1&sig=x", id), nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expired preview = %d", resp.StatusCode)
	}
}
