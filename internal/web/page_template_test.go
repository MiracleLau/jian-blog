package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPageTemplateSelection(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	writeThemeDir(t, e.themesDir, "pagetheme", `
[theme]
name = "Page"
slug = "pagetheme"
version = "1.0.0"

[page_templates.wide]
name = "宽屏"
file = "page-wide.html"
description = "满宽布局"
`, map[string]string{
		"templates/home.html":      `<html><body>home</body></html>`,
		"templates/page.html":      `<html><body>普通页面</body></html>`,
		"templates/page-wide.html": `<html><body>宽屏页面：{{.Post.Title}}</body></html>`,
	})
	resp := e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "pagetheme"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("activate = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "page", "format": "markdown", "title": "关于",
		"path": "/about", "markdown": "正文", "status": "published", "template": "wide",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create page = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/about", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "宽屏页面：关于") {
		t.Fatalf("page template = %d: %s", resp.StatusCode, body)
	}

	// Removing the selection falls back to page.html.
	var pageID uint
	if err := e.db.Raw("SELECT id FROM contents WHERE path = '/about'").Scan(&pageID).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", pageID), e.form(t, map[string]string{
		"kind": "page", "format": "markdown", "title": "关于",
		"path": "/about", "markdown": "正文", "status": "published", "template": "",
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/about", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "普通页面") {
		t.Errorf("fallback page template: %s", body)
	}

	// Switching to a theme without the saved template keeps the key, falls
	// back at render time, and warns in the editor.
	resp = e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "default"}))
	readBody(t, resp)
	if err := e.db.Exec("UPDATE contents SET template = 'wide' WHERE id = ?", pageID).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodGet, "/admin/contents/"+fmt.Sprintf("%d", pageID)+"/edit", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "原来的页面模板已不在当前主题中") {
		t.Error("missing template warning absent")
	}
	resp = e.request(t, http.MethodGet, "/about", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "关于") {
		t.Errorf("page after theme switch = %d", resp.StatusCode)
	}
}
