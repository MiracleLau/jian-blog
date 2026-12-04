package db

import (
	"strings"
	"testing"
	"time"

	"myblog/internal/model"
	"myblog/migrations"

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

func TestMigrateFromPreviousVersion(t *testing.T) {
	dir := t.TempDir()
	gdb, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer Close(gdb)

	if err := gdb.Exec(createMigrationsTable).Error; err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	body, err := migrations.FS.ReadFile("0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001: %v", err)
	}
	for _, stmt := range splitSQL(string(body)) {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatalf("apply 0001: %v", err)
		}
	}
	if err := gdb.Exec(
		"INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
		"0001_init", time.Now().UTC(),
	).Error; err != nil {
		t.Fatalf("record 0001: %v", err)
	}

	if err := Migrate(gdb); err != nil {
		t.Fatalf("upgrade migration: %v", err)
	}
	var versions int64
	if err := gdb.Table("schema_migrations").Count(&versions).Error; err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 5 {
		t.Errorf("migration versions = %d, want 5", versions)
	}
	var contents int
	if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'contents'").
		Scan(&contents).Error; err != nil || contents != 1 {
		t.Errorf("contents table missing after upgrade (%v)", err)
	}
	var themeOptions int
	if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'theme_options'").
		Scan(&themeOptions).Error; err != nil || themeOptions != 1 {
		t.Errorf("theme_options table missing after upgrade (%v)", err)
	}
	var widgets int
	if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'widgets'").
		Scan(&widgets).Error; err != nil || widgets != 1 {
		t.Errorf("widgets table missing after upgrade (%v)", err)
	}
}

func TestMigrateKeepsP2Data(t *testing.T) {
	dir := t.TempDir()
	gdb, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer Close(gdb)
	if err := gdb.Exec(createMigrationsTable).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_init.sql", "0002_content.sql", "0003_theme_options.sql"} {
		body, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, stmt := range splitSQL(string(body)) {
			if err := gdb.Exec(stmt).Error; err != nil {
				t.Fatalf("apply %s: %v", name, err)
			}
		}
		version := strings.TrimSuffix(name, ".sql")
		if err := gdb.Exec("INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
			version, time.Now().UTC()).Error; err != nil {
			t.Fatalf("record %s: %v", name, err)
		}
	}
	now := time.Now().UTC()
	if err := gdb.Exec("INSERT INTO users (username, password_hash, created_at, updated_at) VALUES ('p2', 'x', ?, ?)",
		now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO contents (kind, title, path, format, status, created_at, updated_at, author_id)
		VALUES ('post', 'P2 文章', '/p2', 'markdown', 'published', ?, ?, 1)`, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO tags (name, slug, created_at, updated_at) VALUES ('旧标签', 'old', ?, ?)`,
		now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec("INSERT INTO content_tags (content_id, tag_id) VALUES (1, 1)").Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO revisions (content_id, title, format, markdown, created_at)
		VALUES (1, '旧版本', 'markdown', '旧正文', ?)`, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO theme_options (theme, key, value, updated_at)
		VALUES ('default', 'accent', '#123456', ?)`, now).Error; err != nil {
		t.Fatal(err)
	}

	if err := Migrate(gdb); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var title, accent string
	if err := gdb.Raw("SELECT title FROM contents WHERE path = '/p2'").Scan(&title).Error; err != nil || title != "P2 文章" {
		t.Errorf("content after upgrade = %q (%v)", title, err)
	}
	var revisions, links int64
	if err := gdb.Raw("SELECT count(*) FROM revisions WHERE content_id = 1").Scan(&revisions).Error; err != nil || revisions != 1 {
		t.Errorf("revisions after upgrade = %d (%v)", revisions, err)
	}
	if err := gdb.Raw("SELECT count(*) FROM content_tags WHERE content_id = 1").Scan(&links).Error; err != nil || links != 1 {
		t.Errorf("content tags after upgrade = %d (%v)", links, err)
	}
	if err := gdb.Exec(`INSERT INTO contents (kind, title, path, format, status, created_at, updated_at, author_id)
		VALUES ('page', 'HTML 页面', '/html', 'html', 'draft', ?, ?, 1)`, now, now).Error; err != nil {
		t.Errorf("html format rejected after upgrade: %v", err)
	}
	if err := gdb.Raw("SELECT value FROM theme_options WHERE theme='default' AND key='accent'").Scan(&accent).Error; err != nil || accent != "#123456" {
		t.Errorf("option after upgrade = %q (%v)", accent, err)
	}
	var widgets int
	if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='widgets'").Scan(&widgets).Error; err != nil || widgets != 1 {
		t.Errorf("widgets table missing (%v)", err)
	}
}
