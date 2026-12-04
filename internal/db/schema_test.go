package db

import (
	"testing"
	"time"

	"myblog/internal/model"

	"gorm.io/gorm"
)

func openSchema(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = Close(gdb) })
	if err := Migrate(gdb); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return gdb
}

func createTestUser(t *testing.T, gdb *gorm.DB) model.User {
	t.Helper()
	now := time.Now().UTC()
	user := model.User{Username: "admin", PasswordHash: "x", CreatedAt: now, UpdatedAt: now}
	if err := gdb.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

func TestContentSchemaConstraints(t *testing.T) {
	gdb := openSchema(t)
	user := createTestUser(t, gdb)
	now := time.Now().UTC()

	category := model.Category{Name: "随笔", Slug: "notes", CreatedAt: now, UpdatedAt: now}
	if err := gdb.Create(&category).Error; err != nil {
		t.Fatalf("create category: %v", err)
	}
	if err := gdb.Create(&model.Category{Name: "重复", Slug: "notes", CreatedAt: now, UpdatedAt: now}).Error; err == nil {
		t.Error("duplicate category slug accepted")
	}

	first := model.Content{
		Kind: "post", Title: "第一篇", Path: "/notes/first", Format: "markdown",
		Status: "draft", AuthorID: user.ID, CategoryID: &category.ID,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(&first).Error; err != nil {
		t.Fatalf("create content: %v", err)
	}
	duplicate := first
	duplicate.ID = 0
	if err := gdb.Create(&duplicate).Error; err == nil {
		t.Error("duplicate active path accepted")
	}

	// Soft-deleted paths can be reused; active ones cannot coexist.
	if err := gdb.Delete(&first).Error; err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	second := first
	second.ID = 0
	second.Title = "第二篇"
	second.DeletedAt = gorm.DeletedAt{}
	if err := gdb.Create(&second).Error; err != nil {
		t.Fatalf("reuse soft-deleted path: %v", err)
	}

	tagA := model.Tag{Name: "Go", Slug: "go", CreatedAt: now, UpdatedAt: now}
	tagB := model.Tag{Name: "SQLite", Slug: "sqlite", CreatedAt: now, UpdatedAt: now}
	if err := gdb.Create(&tagA).Error; err != nil {
		t.Fatalf("create tag: %v", err)
	}
	if err := gdb.Create(&tagB).Error; err != nil {
		t.Fatalf("create tag: %v", err)
	}
	if err := gdb.Create(&model.ContentTag{ContentID: second.ID, TagID: tagA.ID}).Error; err != nil {
		t.Fatalf("link tag: %v", err)
	}
	if err := gdb.Create(&model.ContentTag{ContentID: second.ID, TagID: tagA.ID}).Error; err == nil {
		t.Error("duplicate content tag accepted")
	}
	if err := gdb.Unscoped().Delete(&second).Error; err != nil {
		t.Fatalf("hard delete content: %v", err)
	}
	var links int64
	if err := gdb.Model(&model.ContentTag{}).Count(&links).Error; err != nil {
		t.Fatalf("count content tags: %v", err)
	}
	if links != 0 {
		t.Errorf("content_tags not cascaded: %d rows", links)
	}

	redirect := model.Redirect{FromPath: "/old", ToPath: "/notes/first", Code: 301, CreatedAt: now}
	if err := gdb.Create(&redirect).Error; err != nil {
		t.Fatalf("create redirect: %v", err)
	}
	if err := gdb.Create(&model.Redirect{FromPath: "/old", ToPath: "/other", Code: 301, CreatedAt: now}).Error; err == nil {
		t.Error("duplicate redirect source accepted")
	}

	var mediaCount int64
	media := model.Media{Path: "2026/12/a.jpg", MIME: "image/jpeg", Size: 10, OriginalName: "a.jpg", CreatedAt: now}
	if err := gdb.Create(&media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}
	if err := gdb.Model(&model.Media{}).Count(&mediaCount).Error; err != nil || mediaCount != 1 {
		t.Fatalf("media table = %d (%v)", mediaCount, err)
	}

	menu := model.Menu{Name: "主导航", Slug: "primary", CreatedAt: now, UpdatedAt: now}
	if err := gdb.Create(&menu).Error; err != nil {
		t.Fatalf("create menu: %v", err)
	}
	if err := gdb.Create(&model.MenuItem{MenuID: menu.ID, Title: "首页", URL: "/", CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatalf("create menu item: %v", err)
	}
	if err := gdb.Create(&model.MenuItem{MenuID: menu.ID, Title: "空链接", CreatedAt: now, UpdatedAt: now}).Error; err == nil {
		t.Error("menu item without content or url accepted")
	}
}
func TestMergedSchema(t *testing.T) {
	gdb := openSchema(t)
	tables := []string{
		"users", "sessions", "settings", "categories", "contents", "tags",
		"content_tags", "redirects", "revisions", "media", "menus",
		"menu_items", "theme_options", "widgets",
	}
	for _, table := range tables {
		var count int
		if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).
			Scan(&count).Error; err != nil || count != 1 {
			t.Errorf("table %s missing (%v)", table, err)
		}
	}

	var theme string
	if err := gdb.Raw("SELECT value FROM settings WHERE key = 'active_theme'").Scan(&theme).Error; err != nil || theme != "default" {
		t.Errorf("active_theme = %q (%v)", theme, err)
	}

	user := createTestUser(t, gdb)
	now := time.Now().UTC()
	if err := gdb.Exec(`INSERT INTO contents (kind, title, path, format, status, created_at, updated_at, author_id)
		VALUES ('page', 'HTML 页面', '/html', 'html', 'draft', ?, ?, ?)`, now, now, user.ID).Error; err != nil {
		t.Errorf("html format rejected: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO theme_options (theme, key, value, updated_at)
		VALUES ('default', 'accent', '#123456', ?)`, now).Error; err != nil {
		t.Errorf("theme option insert: %v", err)
	}
	var versions int64
	if err := gdb.Table("schema_migrations").Count(&versions).Error; err != nil || versions != 1 {
		t.Errorf("migration versions = %d (%v), want 1", versions, err)
	}
}
