package backup_test

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"myblog/internal/backup"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestCreate(t *testing.T) {
	gdb := testutil.DB(t)
	if err := gdb.Create(&model.Setting{Key: "site_title", Value: "备份测试"}).Error; err != nil {
		t.Fatalf("seed setting: %v", err)
	}
	dataDir := t.TempDir()
	uploads := filepath.Join(dataDir, "uploads", "ab")
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "pic.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "backup.zip")
	if err := backup.Create(context.Background(), gdb, dataDir, out); err != nil {
		t.Fatalf("create backup: %v", err)
	}

	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer reader.Close()
	var hasDB, hasUpload bool
	for _, entry := range reader.File {
		switch entry.Name {
		case "blog.db":
			hasDB = true
			rc, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 16)
			_, _ = rc.Read(buf)
			_ = rc.Close()
			if !strings.HasPrefix(string(buf), "SQLite format 3") {
				t.Errorf("db header = %q", buf)
			}
		case "uploads/ab/pic.png":
			hasUpload = true
		}
	}
	if !hasDB || !hasUpload {
		t.Errorf("zip entries: db=%v uploads=%v", hasDB, hasUpload)
	}
}
