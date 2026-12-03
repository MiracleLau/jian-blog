package web_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeThemeDir(t *testing.T, root, slug, manifest string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, slug)
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theme.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestThemeActivationAndOptions(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	writeThemeDir(t, e.themesDir, "aurora", `
[theme]
name = "Aurora"
slug = "aurora"
version = "1.0.0"
author = "tester"
description = "第二套主题"

[options.accent]
type = "color"
label = "强调色"
default = "#416B5B"

[options.layout]
type = "select"
label = "布局"
default = "list"
choices = [{ value = "list", label = "列表" }, { value = "grid", label = "网格" }]

[options.count]
type = "number"
label = "数量"
default = 3
min = 1
max = 9
`, map[string]string{
		"templates/home.html": `<html><body><div id="aurora">{{themeOption "accent"}}|{{themeOption "layout"}}|{{themeOption "count"}}</div>{{range .Posts}}<a href="{{.Path}}">{{.Title}}</a>{{end}}</body></html>`,
	})

	resp := e.request(t, http.MethodGet, "/admin/theme", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Aurora") {
		t.Fatalf("theme page = %d: %s", resp.StatusCode, body[:min(len(body), 2000)])
	}

	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "aurora"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("activate = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "#416B5B|list|3") {
		t.Errorf("theme options not rendered: %s", body)
	}
	var active string
	if err := e.db.Raw("SELECT value FROM settings WHERE key = 'active_theme'").Scan(&active).Error; err != nil || active != "aurora" {
		t.Errorf("active theme setting = %q (%v)", active, err)
	}

	resp = e.request(t, http.MethodPost, "/admin/theme/options", e.form(t, map[string]string{
		"accent": "#112233", "layout": "grid", "count": "5",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save options = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/", nil)
	if body = readBody(t, resp); !strings.Contains(body, "#112233|grid|5") {
		t.Errorf("saved options not rendered: %s", body)
	}

	// A bad value is rejected and the saved value stays.
	resp = e.request(t, http.MethodPost, "/admin/theme/options", e.form(t, map[string]string{
		"accent": "red", "layout": "grid", "count": "5",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid option = %d, want 400", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/", nil)
	if body = readBody(t, resp); !strings.Contains(body, "#112233") {
		t.Error("invalid save changed stored option")
	}

	// Options survive a reload of the store and switching themes.
	var stored string
	if err := e.db.Raw("SELECT value FROM theme_options WHERE theme = 'aurora' AND key = 'accent'").Scan(&stored).Error; err != nil || stored != "#112233" {
		t.Errorf("persisted option = %q (%v)", stored, err)
	}
	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "default"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "aurora"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	if body = readBody(t, resp); !strings.Contains(body, "#112233") {
		t.Error("options lost after theme switch")
	}
}

func TestInvalidThemeShowsError(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	writeThemeDir(t, e.themesDir, "broken", "not toml = [", nil)

	resp := e.request(t, http.MethodGet, "/admin/theme", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "broken") {
		t.Fatalf("theme page = %d: %s", resp.StatusCode, body[:min(len(body), 2000)])
	}
	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "broken"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "%E5%90%AF%E7%94%A8%E5%A4%B1%E8%B4%A5") {
		t.Fatalf("activate broken = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var active string
	if err := e.db.Raw("SELECT value FROM settings WHERE key = 'active_theme'").Scan(&active).Error; err != nil || active == "broken" {
		t.Errorf("broken theme activated: %q (%v)", active, err)
	}
}

func TestBundledSecondTheme(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/theme", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "晨光") {
		t.Fatalf("bundled theme not listed")
	}

	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "第二套主题",
		"path": "/aurora-post", "markdown": "正文", "status": "published",
	}))
	readBody(t, resp)

	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "aurora"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("activate aurora = %d", resp.StatusCode)
	}
	for _, path := range []string{"/", "/archive", "/search", "/aurora-post"} {
		resp = e.request(t, http.MethodGet, path, nil)
		body = readBody(t, resp)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "aurora-") {
			t.Errorf("%s with aurora = %d", path, resp.StatusCode)
		}
	}
	resp = e.request(t, http.MethodGet, "/missing-page", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("aurora 404 = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "default"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "第二套主题") {
		t.Errorf("content lost after switching back: %d", resp.StatusCode)
	}
}
