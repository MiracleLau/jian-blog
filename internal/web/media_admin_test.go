package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"myblog/internal/model"
)

func TestMediaLibraryDeleteAndPagination(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	var created []model.Media
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		item := model.Media{
			Path: fmt.Sprintf("/uploads/f%02d.png", i), MIME: "image/png",
			OriginalName: fmt.Sprintf("f%02d.png", i), CreatedAt: now.Add(time.Duration(i) * time.Second),
		}
		if err := e.db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		created = append(created, item)
	}

	// A referenced file is not deleted.
	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "用图", "path": "/uses-media",
		"markdown": "![x](" + created[0].Path + ")", "status": "published",
	}))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/media/%d/delete", created[0].ID), e.form(t, nil))
	readBody(t, resp)
	location, _ := url.QueryUnescape(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(location, "引用") {
		t.Errorf("referenced delete = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var count int64
	e.db.Model(&model.Media{}).Where("id = ?", created[0].ID).Count(&count)
	if count != 1 {
		t.Error("referenced media row was deleted")
	}

	resp = e.request(t, http.MethodPost, fmt.Sprintf("/admin/media/%d/delete", created[1].ID), e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	var remaining int64
	e.db.Model(&model.Media{}).Count(&remaining)
	if remaining != 4 {
		t.Errorf("remaining = %d", remaining)
	}

	resp = e.request(t, http.MethodGet, "/admin/media", nil)
	body := readBody(t, resp)
	if !strings.Contains(body, "共 4 个文件") {
		t.Errorf("library count text missing: %s", body[:min(len(body), 400)])
	}
}

func TestMediaOrphanCleanup(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	var items []model.Media
	for i := 0; i < 3; i++ {
		item := model.Media{
			Path:         fmt.Sprintf("/uploads/orphan%d.png", i),
			MIME:         "image/png",
			OriginalName: fmt.Sprintf("orphan%d.png", i),
			CreatedAt:    time.Now().UTC(),
		}
		if err := e.db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	resp := e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "用图", "path": "/orphan-ref",
		"markdown": "![x](" + items[0].Path + ")", "status": "published",
	}))
	readBody(t, resp)

	resp = e.request(t, http.MethodGet, "/admin/media", nil)
	body := readBody(t, resp)
	if !strings.Contains(body, "清理 2 个无主文件") {
		t.Fatalf("orphan count missing: %s", body[:min(len(body), 600)])
	}

	resp = e.request(t, http.MethodPost, "/admin/media/orphans/delete", e.form(t, nil))
	readBody(t, resp)
	location, _ := url.QueryUnescape(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(location, "已清理 2 个") {
		t.Fatalf("cleanup = %d %q", resp.StatusCode, location)
	}

	var remaining []model.Media
	e.db.Find(&remaining)
	if len(remaining) != 1 || remaining[0].ID != items[0].ID {
		t.Errorf("remaining = %+v", remaining)
	}
}
