package backup_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"myblog/internal/backup"
	"myblog/internal/content"
	"myblog/internal/db"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestRestoreRoundTrip(t *testing.T) {
	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "backup-admin", PasswordHash: "x"})
	store := content.New(gdb)
	item, err := store.Create(context.Background(), content.Input{
		Kind: model.KindPost, Title: "恢复文章", Path: "/restored",
		Format: model.FormatMarkdown, Markdown: "正文", Status: model.StatusDraft,
		AuthorID: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = item

	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "uploads", "2026", "01"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "uploads", "2026", "01", "pic.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.Media{Path: "/uploads/2026/01/pic.png", MIME: "image/png", Size: 3, OriginalName: "pic.png"})
	gdb.Exec("INSERT INTO theme_options (theme, key, value, updated_at) VALUES ('default','accent','#123456',CURRENT_TIMESTAMP)")
	zipPath := filepath.Join(dataDir, "out.zip")
	if err := backup.Create(context.Background(), gdb, dataDir, zipPath); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatal(err)
	}

	empty := t.TempDir()
	if err := backup.Restore(zipPath, empty, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(empty, "blog.db")); err != nil {
		t.Fatal("restored db missing")
	}

	// Refusing to overwrite without force.
	if err := backup.Restore(zipPath, empty, false); err == nil {
		t.Error("restore without force overwrote existing db")
	}
	if err := backup.Restore(zipPath, empty, true); err != nil {
		t.Fatalf("restore force: %v", err)
	}

	// The restored database opens and contains the content.
	gdb2, err := db.Open(empty)
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer db.Close(gdb2)
	var count int64
	gdb2.Model(&model.Content{}).Count(&count)
	if count != 1 {
		t.Errorf("restored contents = %d", count)
	}
	var mediaCount int64
	gdb2.Model(&model.Media{}).Count(&mediaCount)
	if mediaCount != 1 {
		t.Errorf("restored media = %d", mediaCount)
	}
	var accent string
	gdb2.Raw("SELECT value FROM theme_options WHERE theme='default' AND key='accent'").Scan(&accent)
	if accent != "#123456" {
		t.Errorf("restored theme option = %q", accent)
	}
	if _, err := os.Stat(filepath.Join(empty, "uploads/2026/01/pic.png")); err != nil {
		t.Error("restored upload missing")
	}
}
