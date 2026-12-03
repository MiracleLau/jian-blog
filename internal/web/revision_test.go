package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"myblog/internal/model"
)

func TestRevisionRestore(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "版本文章",
		"path": "/revision", "markdown": "最初的内容", "status": "published",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create = %d", resp.StatusCode)
	}
	var item model.Content
	if err := e.db.Where("path = ?", "/revision").First(&item).Error; err != nil {
		t.Fatal(err)
	}

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d", item.ID),
		e.form(t, map[string]string{
			"kind": "post", "format": "markdown", "title": "版本文章",
			"path": "/revision", "status": "published", "markdown": "后来的内容",
		}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("update = %d", resp.StatusCode)
	}
	var rev model.Revision
	if err := e.db.Where("content_id = ?", item.ID).First(&rev).Error; err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !strings.Contains(rev.Markdown, "最初的内容") {
		t.Fatalf("snapshot body = %q", rev.Markdown)
	}

	resp = e.request(t, http.MethodGet, fmt.Sprintf("/admin/contents/%d/edit", item.ID), nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "版本历史") {
		t.Fatalf("editor revisions = %d", resp.StatusCode)
	}

	if err := e.db.First(&item, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/contents/%d/revisions/%d/restore", item.ID, rev.ID),
		e.form(t, map[string]string{"version": fmt.Sprint(item.UpdatedAt.UnixNano())}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore = %d", resp.StatusCode)
	}
	var restored model.Content
	if err := e.db.First(&restored, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if restored.Format != model.FormatMarkdown || !strings.Contains(restored.Markdown, "最初的内容") {
		t.Errorf("restored = %+v", restored)
	}
	var snapshots int64
	e.db.Model(&model.Revision{}).Where("content_id = ?", item.ID).Count(&snapshots)
	if snapshots != 2 {
		t.Errorf("snapshots after restore = %d, want 2", snapshots)
	}
}
