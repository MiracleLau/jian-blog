package web_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func createCategory(t *testing.T, e *testEnv, values map[string]string) {
	t.Helper()
	resp := e.request(t, http.MethodPost, "/admin/categories", e.form(t, values))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create category %v = %d", values, resp.StatusCode)
	}
}

func categoryIDBySlug(t *testing.T, e *testEnv, slug string) uint {
	t.Helper()
	var id uint
	if err := e.db.Raw("SELECT id FROM categories WHERE slug = ?", slug).Scan(&id).Error; err != nil || id == 0 {
		t.Fatalf("category %q not found (%v)", slug, err)
	}
	return id
}

func TestCategoryAdminAndArchive(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodGet, "/admin/categories", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "新建分类") {
		t.Fatalf("categories page = %d", resp.StatusCode)
	}

	createCategory(t, e, map[string]string{"name": "技术", "description": "写代码"})
	parentID := categoryIDBySlug(t, e, "技术")
	createCategory(t, e, map[string]string{"name": "Go", "parent_id": strconv.FormatUint(uint64(parentID), 10)})
	childID := categoryIDBySlug(t, e, "go")
	createCategory(t, e, map[string]string{"name": "生活"})
	otherID := categoryIDBySlug(t, e, "生活")

	// The editor offers both levels and preselects the saved category.
	resp = e.request(t, http.MethodGet, "/admin/contents/new?kind=post&format=markdown", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, `name="category_id"`) || !strings.Contains(body, "· Go") {
		t.Errorf("editor category select missing: %s", body[:min(len(body), 1500)])
	}

	resp = e.request(t, http.MethodPost, "/admin/contents", e.form(t, map[string]string{
		"kind": "post", "format": "markdown", "title": "子分类文章", "path": "/child-post",
		"markdown": "正文", "status": "published",
		"category_id": strconv.FormatUint(uint64(childID), 10),
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create post = %d", resp.StatusCode)
	}
	var stored uint
	e.db.Raw("SELECT category_id FROM contents WHERE path = '/child-post'").Scan(&stored)
	if stored != childID {
		t.Errorf("stored category = %d, want %d", stored, childID)
	}

	// Parent archive includes child posts; unrelated categories do not.
	for path, want := range map[string]bool{
		"/category/技术": true,
		"/category/go": true,
		"/category/生活": false,
	} {
		resp = e.request(t, http.MethodGet, path, nil)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s = %d", path, resp.StatusCode)
			continue
		}
		if got := strings.Contains(body, "子分类文章"); got != want {
			t.Errorf("%s contains post = %v, want %v", path, got, want)
		}
	}

	// A new category shows up in the edit form pre-selected.
	resp = e.request(t, http.MethodGet, "/admin/contents/"+strconv.FormatUint(uint64(contentIDByPath(t, e, "/child-post")), 10)+"/edit", nil)
	body = readBody(t, resp)
	if !strings.Contains(body, `<option value="`+strconv.FormatUint(uint64(childID), 10)+`" selected>· Go</option>`) {
		t.Errorf("saved category not selected in editor")
	}

	// Moving a parent under its child is rejected.
	resp = e.request(t, http.MethodPost, "/admin/categories/"+strconv.FormatUint(uint64(parentID), 10),
		e.form(t, map[string]string{"name": "技术", "parent_id": strconv.FormatUint(uint64(childID), 10)}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("cycle update = %d, want 400", resp.StatusCode)
	}

	// Deleting the child moves its post to the parent.
	resp = e.request(t, http.MethodPost, "/admin/categories/"+strconv.FormatUint(uint64(childID), 10)+"/delete", e.form(t, nil))
	readBody(t, resp)
	var afterChild uint
	e.db.Raw("SELECT category_id FROM contents WHERE path = '/child-post'").Scan(&afterChild)
	if afterChild != parentID {
		t.Errorf("post category after deleting child = %d, want %d", afterChild, parentID)
	}

	// Deleting the remaining top category clears the post category.
	resp = e.request(t, http.MethodPost, "/admin/categories/"+strconv.FormatUint(uint64(parentID), 10)+"/delete", e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete category = %d", resp.StatusCode)
	}
	var after uint
	e.db.Raw("SELECT category_id FROM contents WHERE path = '/child-post'").Scan(&after)
	if after != 0 {
		t.Errorf("post category after deleting top parent = %d, want 0", after)
	}
	_ = otherID
}

func contentIDByPath(t *testing.T, e *testEnv, path string) uint {
	t.Helper()
	var id uint
	if err := e.db.Raw("SELECT id FROM contents WHERE path = ?", path).Scan(&id).Error; err != nil || id == 0 {
		t.Fatalf("content %q not found (%v)", path, err)
	}
	return id
}
