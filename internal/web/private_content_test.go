package web_test

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"myblog/internal/model"
)

func (e *testEnv) createContent(t *testing.T, fields map[string]string) uint {
	t.Helper()
	form := map[string]string{"kind": "post", "format": "markdown", "status": "published"}
	for key, value := range fields {
		form[key] = value
	}
	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, form))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create content = %d", resp.StatusCode)
	}
	return idFromLocation(t, resp.Header.Get("Location"))
}

func TestPasswordContent(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	id := e.createContent(t, map[string]string{
		"title": "密码文章", "path": "/secret", "markdown": "机密正文",
		"visibility": "password", "password": "secret12",
	})

	resp := e.request(t, http.MethodGet, "/secret", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `name="password"`) {
		t.Fatalf("locked page = %d", resp.StatusCode)
	}
	if strings.Contains(body, "机密正文") {
		t.Error("locked page leaked content")
	}

	for _, path := range []string{"/", "/archive", "/feed.xml", "/sitemap.xml"} {
		resp = e.request(t, http.MethodGet, path, nil)
		body = readBody(t, resp)
		if strings.Contains(body, "密码文章") {
			t.Errorf("%s leaked password content", path)
		}
	}

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/unlock/%d", id), e.form(t, map[string]string{
		"password": "wrong-password",
	}))
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "密码不正确") {
		t.Fatalf("wrong password = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/unlock/%d", id), e.form(t, map[string]string{
		"password": "secret12",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/secret" {
		t.Fatalf("unlock = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp = e.request(t, http.MethodGet, "/secret", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "机密正文") {
		t.Fatalf("unlocked page = %d", resp.StatusCode)
	}

	// Changing the password invalidates the old unlock cookie.
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", id), e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "密码文章", "path": "/secret",
		"status": "published", "markdown": "机密正文",
		"visibility": "password", "password": "newsecret12",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("change password = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/secret", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, `name="password"`) {
		t.Error("old unlock cookie still works after password change")
	}
}

func TestPrivateContent(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	id := e.createContent(t, map[string]string{
		"title": "私密文章", "path": "/private", "markdown": "私密正文",
		"visibility": "private",
	})

	resp := e.request(t, http.MethodGet, "/private", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "私密正文") {
		t.Fatalf("author view = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)

	resp = e.request(t, http.MethodGet, "/private", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther ||
		!strings.HasPrefix(resp.Header.Get("Location"), "/admin/login?next=") {
		t.Fatalf("anonymous private = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	for _, path := range []string{"/", "/archive", "/feed.xml", "/sitemap.xml"} {
		resp = e.request(t, http.MethodGet, path, nil)
		body = readBody(t, resp)
		if strings.Contains(body, "私密文章") {
			t.Errorf("%s leaked private content", path)
		}
	}

	other := model.User{Username: "other", PasswordHash: "x"}
	if err := e.db.Create(&other).Error; err != nil {
		t.Fatalf("create other user: %v", err)
	}
	if err := e.db.Model(&model.Content{}).Where("id = ?", id).
		Update("author_id", other.ID).Error; err != nil {
		t.Fatalf("move author: %v", err)
	}
	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin", "password": "correct-horse-9", "next": "/admin/",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	resp = e.request(t, http.MethodGet, "/private", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("non-author private = %d, want 404", resp.StatusCode)
	}
}

func TestAutosaveKeepsVisibility(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	id := e.createContent(t, map[string]string{
		"title": "自动保存", "path": "/autosave-private", "markdown": "原正文",
		"visibility": "password", "password": "secret12",
	})

	var before model.Content
	if err := e.db.First(&before, id).Error; err != nil {
		t.Fatalf("read before: %v", err)
	}

	resp := e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/autosave", id), e.form(t, map[string]string{
		"title": "自动保存", "format": "markdown", "markdown": "新正文",
		"version": strconv.FormatInt(before.UpdatedAt.UnixNano(), 10),
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("autosave = %d", resp.StatusCode)
	}

	var after model.Content
	if err := e.db.First(&after, id).Error; err != nil {
		t.Fatalf("read after: %v", err)
	}
	if after.Visibility != model.VisibilityPassword || after.PasswordHash != before.PasswordHash {
		t.Errorf("autosave changed visibility: %+v", after)
	}
	if !strings.Contains(after.Markdown, "新正文") {
		t.Errorf("autosave did not save body")
	}

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", id), nil)
	body := readBody(t, resp)
	if !strings.Contains(body, `name="visibility"`) || !strings.Contains(body, `value="password" selected`) {
		t.Error("editor missing visibility fields")
	}
}
