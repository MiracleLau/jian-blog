package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"myblog/internal/model"
)

func TestAutosaveAndConflict(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "自动保存",
		"path": "/autosave", "markdown": "第一版", "status": "published",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}
	var item model.Content
	if err := e.db.Where("path = ?", "/autosave").First(&item).Error; err != nil {
		t.Fatal(err)
	}
	version := item.UpdatedAt.UnixNano()

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/autosave", item.ID),
		e.form(t, map[string]string{
			"version": fmt.Sprint(version), "title": "自动保存",
			"format": "markdown", "markdown": "第二版",
		}))
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("autosave = %d: %s", resp.StatusCode, body)
	}
	var result struct {
		OK      bool   `json:"ok"`
		Version int64  `json:"version"`
		SavedAt string `json:"savedAt"`
	}
	if err := json.Unmarshal([]byte(body), &result); err != nil || !result.OK || result.SavedAt == "" {
		t.Fatalf("autosave response = %s (%v)", body, err)
	}
	if result.Version == 0 || result.Version == version {
		t.Errorf("autosave version = %d, old %d", result.Version, version)
	}
	var saved model.Content
	if err := e.db.First(&saved, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved.Markdown, "第二版") || saved.Status != model.StatusPublished || saved.Path != "/autosave" {
		t.Errorf("saved = %+v", saved)
	}

	// A stale version stops the autosave with 409.
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/autosave", item.ID),
		e.form(t, map[string]string{
			"version": fmt.Sprint(version), "format": "markdown", "markdown": "旧窗口",
		}))
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, "其他") {
		t.Fatalf("stale autosave = %d: %s", resp.StatusCode, body)
	}

	// Normal saves use the same check.
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", item.ID),
		e.form(t, map[string]string{
			"kind": "post", "format": "markdown", "title": "自动保存",
			"path": "/autosave", "markdown": "旧窗口", "status": "published",
			"version": fmt.Sprint(version),
		}))
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, "其他地方修改") {
		t.Fatalf("stale save = %d: %s", resp.StatusCode, body[:min(len(body), 300)])
	}

}
