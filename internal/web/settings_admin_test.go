package web_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSettingsPage(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/settings", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `name="site_title"`) {
		t.Fatalf("settings page = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "测试博客") {
		t.Error("settings page missing current site title")
	}
	if !strings.Contains(body, `name="site_subtitle"`) || !strings.Contains(body, "一个安静的角落，用来写点东西。") {
		t.Error("settings page missing subtitle default")
	}

	resp = e.request(t, http.MethodPost, "/admin/settings", e.form(t, map[string]string{
		"site_title":       "新名字",
		"site_subtitle":    "自定义副标题",
		"site_description": "一个测试站点",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save settings = %d, want 303", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, "新名字") || !strings.Contains(body, "自定义副标题") ||
		!strings.Contains(body, `content="一个测试站点"`) {
		t.Errorf("home page missing saved settings")
	}

	// Over-long title is rejected and the submitted value is kept in the form.
	resp = e.request(t, http.MethodPost, "/admin/settings", e.form(t, map[string]string{
		"site_title": strings.Repeat("长", 61),
	}))
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "60 个字符") {
		t.Fatalf("long title = %d", resp.StatusCode)
	}
}
