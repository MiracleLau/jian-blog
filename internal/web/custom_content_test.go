package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"myblog/internal/model"
)

func TestHTMLPageAndCustomWidget(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	// Nothing custom yet: the strict CSP still applies.
	resp := e.request(t, http.MethodGet, "/", nil)
	readBody(t, resp)
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'nonce-") {
		t.Fatalf("home CSP = %s", csp)
	}

	first := `<div class="stat">统计组件</div><script>window.__custom = 1</script><iframe src="https://example.com/embed"></iframe>`
	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "page", "format": "html", "title": "自定义页面",
		"path": "/custom-page", "status": "published", "markdown": first,
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create html page = %d", resp.StatusCode)
	}
	id := idFromLocation(t, resp.Header.Get("Location"))

	var item model.Content
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatal(err)
	}
	if item.Format != model.FormatHTML || item.HTML != first {
		t.Fatalf("stored page = %+v", item)
	}
	if !strings.Contains(item.Text, "统计组件") || strings.Contains(item.Text, "window.__custom") {
		t.Errorf("page text = %q", item.Text)
	}

	resp = e.request(t, http.MethodGet, "/custom-page", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, first) {
		t.Fatalf("custom page = %d: %s", resp.StatusCode, body)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'unsafe-inline' https:") || !strings.Contains(csp, "frame-src *") {
		t.Errorf("custom page CSP = %s", csp)
	}

	resp = e.request(t, http.MethodGet, "/admin/contents?kind=page", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "自定义页面") || !strings.Contains(body, `class="active"><b>页</b>`) {
		t.Error("page list missing page or pages nav is not active")
	}

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "html-source") || !strings.Contains(body, "window.__custom") {
		t.Error("editor does not show raw HTML source")
	}

	// Autosave keeps raw HTML instead of rendering it as Markdown.
	second := `<p id="v2">第二版</p><script>window.__custom = 2</script>`
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/autosave", id), e.form(t, map[string]string{
		"title": "自定义页面", "markdown": second, "version": fmt.Sprint(item.UpdatedAt.UnixNano()),
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("autosave = %d", resp.StatusCode)
	}
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatal(err)
	}
	if item.HTML != second {
		t.Fatalf("autosaved HTML = %q", item.HTML)
	}

	// A full update snapshots the previous version; restore must keep HTML.
	third := `<p id="v3">第三版</p>`
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", id), e.form(t, map[string]string{
		"kind": "page", "format": "html", "title": "自定义页面",
		"path": "/custom-page", "status": "published", "markdown": third,
		"version": fmt.Sprint(item.UpdatedAt.UnixNano()),
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("update = %d", resp.StatusCode)
	}
	var revision model.Revision
	if err := e.db.Where("content_id = ?", id).Order("id DESC").First(&revision).Error; err != nil {
		t.Fatal(err)
	}
	if revision.Format != model.FormatHTML || revision.Markdown != second {
		t.Fatalf("revision = %+v", revision)
	}
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost,
		fmt.Sprintf("/admin/contents/%d/revisions/%d/restore", id, revision.ID),
		e.form(t, map[string]string{"version": fmt.Sprint(item.UpdatedAt.UnixNano())}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore = %d", resp.StatusCode)
	}
	if err := e.db.First(&item, id).Error; err != nil {
		t.Fatal(err)
	}
	if item.HTML != second {
		t.Fatalf("restored HTML = %q", item.HTML)
	}

	// Custom widget: raw HTML reaches the page and relaxes its CSP.
	widget := `<div id="analytics">统计</div><script>window.__stat = 1</script>`
	resp = e.request(t, http.MethodPost, "/admin/widgets", e.form(t, map[string]string{
		"area": "sidebar", "type": "custom", "title": "统计", "config": widget,
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create custom widget = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, widget) {
		t.Fatalf("custom widget missing from home: %s", body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src *") {
		t.Errorf("widget home CSP = %s", csp)
	}

	var widgetID uint
	if err := e.db.Raw("SELECT id FROM widgets WHERE type = 'custom'").Scan(&widgetID).Error; err != nil {
		t.Fatal(err)
	}
	updated := `<div id="analytics-v2">统计 2</div>`
	resp = e.request(t, http.MethodPost, "/admin/widgets/update", e.form(t, map[string]string{
		"id": fmt.Sprint(widgetID), "title": "统计 2", "config": updated,
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, updated) || strings.Contains(body, `id="analytics"`) {
		t.Errorf("updated widget = %s", body)
	}

	// Disabling the last custom content brings the strict CSP back.
	resp = e.request(t, http.MethodPost, "/admin/widgets/toggle", e.form(t, map[string]string{
		"id": fmt.Sprint(widgetID),
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodGet, "/", nil)
	readBody(t, resp)
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'nonce-") {
		t.Errorf("home CSP after disabling widget = %s", csp)
	}
}
