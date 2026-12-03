package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestWidgetsAdminAndPublic(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "侧栏可见",
		"path": "/sidebar-post", "markdown": "正文", "status": "published",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create post = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/admin/widgets", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "添加小工具") {
		t.Fatalf("widgets page = %d", resp.StatusCode)
	}

	for _, form := range []map[string]string{
		{"area": "sidebar", "type": "recent_posts"},
		{"area": "sidebar", "type": "links", "title": "友邻", "config": "示例 | https://example.com\n站内 | /archive"},
		{"area": "footer", "type": "tags", "title": "标签"},
	} {
		resp = e.request(t, http.MethodPost, "/admin/widgets", e.form(t, form))
		readBody(t, resp)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("create widget %+v = %d", form, resp.StatusCode)
		}
	}

	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("home = %d", resp.StatusCode)
	}
	for _, want := range []string{"最新文章", "侧栏可见", "友邻", "https://example.com"} {
		if !strings.Contains(body, want) {
			t.Errorf("home missing %q", want)
		}
	}
	if strings.Contains(body, "标签") {
		t.Error("footer widget leaked into sidebar")
	}

	// Disabled widgets disappear from public pages.
	var recentID, linkID uint
	if err := e.db.Raw("SELECT id FROM widgets WHERE type = 'recent_posts'").Scan(&recentID).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Raw("SELECT id FROM widgets WHERE type = 'links'").Scan(&linkID).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost, "/admin/widgets/toggle", e.form(t, map[string]string{
		"id": fmt.Sprint(recentID),
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if strings.Contains(body, "最新文章") {
		t.Error("disabled widget still rendered")
	}

	resp = e.request(t, http.MethodPost, "/admin/widgets/move", e.form(t, map[string]string{
		"id": fmt.Sprint(linkID), "direction": "up",
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/widgets/delete", e.form(t, map[string]string{"id": fmt.Sprint(linkID)}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if strings.Contains(body, "友邻") {
		t.Error("deleted widget still rendered")
	}
}

func TestWidgetThemeOverride(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	writeThemeDir(t, e.themesDir, "widgettheme", `
[theme]
name = "Widget"
slug = "widgettheme"
version = "1.0.0"

[widget_areas]
sidebar = "侧边栏"
`, map[string]string{
		"templates/home.html":       `<html><body>{{template "partials/sidebar.html" .}}</body></html>`,
		"partials/sidebar.html":     `{{with index .Widgets "sidebar"}}{{range .}}<div class="w" data-type="{{.Type}}">{{.HTML}}</div>{{end}}{{end}}`,
		"widgets/recent_posts.html": `<p class="custom-widget">自定义：{{.Title}} 共 {{len .Links}} 篇</p>`,
	})
	resp := e.request(t, http.MethodPost, "/admin/theme/activate", e.form(t, map[string]string{"slug": "widgettheme"}))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/widgets", e.form(t, map[string]string{"area": "sidebar", "type": "recent_posts"}))
	readBody(t, resp)

	resp = e.request(t, http.MethodGet, "/", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "自定义：最新文章 共 0 篇") {
		t.Fatalf("override widget = %d: %s", resp.StatusCode, body)
	}
}
