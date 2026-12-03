package web_test

import (
	"archive/zip"
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func zipTheme(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		entry, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (e *testEnv) multipartPost(t *testing.T, path string, csrf string, data []byte) *http.Response {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("csrf_token", csrf)
	part, _ := w.CreateFormFile("theme_zip", "demo.zip")
	part.Write(data)
	w.Close()

	req, err := http.NewRequest(http.MethodPost, e.ts.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestThemeInstallPreviewShortcodes(t *testing.T) {
	e := newEnvWithLua(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	zip := zipTheme(t, map[string]string{
		"demo/theme.toml": `[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
`,
		"demo/theme.lua": `filter("hi", function() return "来自Lua" end)
shortcode("note", function(text, attrs)
  return '<mark class="note" data-tone="' .. attrs.tone .. '">' .. text .. '</mark>'
end)
`,
		"demo/templates/home.html":   `<html><body>{{ lua_hi }}|demo-home</body></html>`,
		"demo/templates/single.html": `<html><body>{{ lua_hi }}|{{.Content}}</body></html>`,
	})
	resp := e.multipartPost(t, "/admin/theme/install", e.csrf(t), zip)
	readBody(t, resp)
	location, _ := url.QueryUnescape(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(location, "已安装主题") {
		t.Fatalf("install = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Preview affects only this browser and does not activate the theme.
	resp = e.request(t, http.MethodPost, "/admin/theme/preview", e.form(t, map[string]string{"slug": "demo"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("preview start = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/", nil)
	body := readBody(t, resp)
	if !strings.Contains(body, "来自Lua|demo-home") {
		t.Fatalf("preview not rendered: %s", body[:min(len(body), 2000)])
	}
	if !strings.Contains(resp.Header.Get("X-Robots-Tag"), "noindex") {
		t.Error("preview page missing noindex")
	}
	if !strings.Contains(body, "退出预览") || !strings.Contains(body, `action="/admin/theme/preview/stop"`) {
		t.Error("preview page has no way to exit")
	}
	fresh := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	freshResp, err := fresh.Get(e.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if other := readBody(t, freshResp); strings.Contains(other, "demo-home") {
		t.Error("preview leaked to other browsers")
	}
	var active string
	if err := e.db.Raw("SELECT value FROM settings WHERE key='active_theme'").Scan(&active).Error; err != nil || active == "demo" {
		t.Errorf("preview activated theme: %q (%v)", active, err)
	}

	// Create a post, publish, verify shortcodes expanded in the article body.
	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "短代码", "path": "/sc",
		"markdown": "正文\n\n[note tone=\"tip\"]要点[/note]",
		"status":   "published",
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/sc", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, `<mark class="note" data-tone="tip">要点</mark>`) {
		t.Errorf("shortcode not expanded: %s", body[:min(len(body), 2000)])
	}

	// An off-site back target is ignored so the exit form cannot be an open redirect.
	resp = e.request(t, http.MethodPost, "/admin/theme/preview/stop", e.form(t, map[string]string{"back": "//evil.example"}))
	readBody(t, resp)
	if loc := resp.Header.Get("Location"); strings.Contains(loc, "evil.example") {
		t.Errorf("open redirect: %q", loc)
	}

	// Exit preview from the bar returns to the page being previewed.
	resp = e.request(t, http.MethodPost, "/admin/theme/preview", e.form(t, map[string]string{"slug": "demo"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/theme/preview/stop", e.form(t, map[string]string{"back": "/sc?a=1"}))
	readBody(t, resp)
	if loc := resp.Header.Get("Location"); loc != "/sc?a=1" {
		t.Errorf("preview stop back = %q", loc)
	}
	resp = e.request(t, http.MethodGet, "/", nil)
	if body = readBody(t, resp); strings.Contains(body, "demo-home") {
		t.Error("preview still active after stop")
	}
}

func TestThemeInstallRejectsTraversalZip(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	zip := zipTheme(t, map[string]string{
		"demo/theme.toml": `[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
`,
		"../escape.txt": "boom",
	})
	resp := e.multipartPost(t, "/admin/theme/install", e.csrf(t), zip)
	readBody(t, resp)
	location, _ := url.QueryUnescape(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(location, "非法路径") {
		t.Fatalf("traversal zip = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestThemeRollbackEndpoint(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	install := func(marker string) {
		zip := zipTheme(t, map[string]string{
			"demo/theme.toml": `[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
`,
			"demo/templates/home.html": `<html><body>` + marker + `</body></html>`,
		})
		resp := e.multipartPost(t, "/admin/theme/install", e.csrf(t), zip)
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("install %s = %d", marker, resp.StatusCode)
		}
	}
	install("v1-home")
	install("v2-home")

	resp := e.request(t, http.MethodGet, "/admin/theme", nil)
	if body := readBody(t, resp); !strings.Contains(body, "回滚") {
		t.Error("rollback button missing from theme page")
	}

	resp = e.request(t, http.MethodPost, "/admin/theme/rollback", e.form(t, map[string]string{"slug": "demo"}))
	readBody(t, resp)
	location, _ := url.QueryUnescape(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(location, "已回滚") {
		t.Fatalf("rollback = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "demo"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	if body := readBody(t, resp); !strings.Contains(body, "v1-home") {
		t.Errorf("rollback did not restore v1: %s", body[:min(len(body), 500)])
	}
}

func TestReinstallActiveThemeReloads(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	install := func(marker string) {
		zip := zipTheme(t, map[string]string{
			"demo/theme.toml": `[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
`,
			"demo/templates/home.html": `<html><body>` + marker + `</body></html>`,
		})
		resp := e.multipartPost(t, "/admin/theme/install", e.csrf(t), zip)
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("install %s = %d", marker, resp.StatusCode)
		}
	}
	install("v1-home")
	resp := e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "demo"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	if body := readBody(t, resp); !strings.Contains(body, "v1-home") {
		t.Fatalf("active theme = %s", body)
	}

	install("v2-home")
	resp = e.request(t, http.MethodGet, "/", nil)
	if body := readBody(t, resp); !strings.Contains(body, "v2-home") {
		t.Errorf("active theme not reloaded after reinstall: %s", body[:min(len(body), 500)])
	}
}
