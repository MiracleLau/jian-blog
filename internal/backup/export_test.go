package backup_test

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"myblog/internal/backup"
	"myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestExportMarkdown(t *testing.T) {
	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "export-admin", PasswordHash: "x"})
	store := content.New(gdb)
	ctx := context.Background()
	if _, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "Markdown 文章", Path: "/notes/md",
		Format: model.FormatMarkdown, Markdown: "# 正文\n\n内容", Status: model.StatusPublished,
		AuthorID: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, content.Input{
		Kind: model.KindPage, Title: "页面", Path: "/notes/page",
		Format: model.FormatMarkdown, Markdown: "页面正文", Status: model.StatusDraft, AuthorID: 1,
	}); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "uploads", "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "uploads", "ab", "pic.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dataDir, "export.zip")
	if err := backup.ExportMarkdown(ctx, gdb, dataDir, out); err != nil {
		t.Fatalf("export: %v", err)
	}
	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	entries := make(map[string]string)
	for _, file := range reader.File {
		src, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(src)
		src.Close()
		entries[file.Name] = string(body)
	}
	md, ok := entries["notes/md.md"]
	if !ok {
		t.Fatalf("missing markdown entry: %v", keys(entries))
	}
	for _, want := range []string{"title: \"Markdown 文章\"", "path: \"/notes/md\"", "status: published", "# 正文"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q", want)
		}
	}
	if _, ok := entries["notes/page.md"]; !ok {
		t.Error("page markdown not exported")
	}
	if entries["uploads/ab/pic.png"] != "png" {
		t.Error("upload not exported")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	return out
}
