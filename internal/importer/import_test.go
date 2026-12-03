package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"myblog/internal/content"
	"myblog/internal/importer"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func writeImportDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(name, body string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("notes/first.md", `---
title: "第一篇文章"
path: "/notes/first"
kind: post
status: published
date: 2026-01-02T03:04:05Z
format: markdown
category: "随笔"
tags: ["Go", "笔记"]
---

正文第一段。

![图](/uploads/2026/01/pic.png)
`)
	write("about.md", `---
title: "关于"
path: "/about"
kind: page
status: draft
format: markdown
---

关于正文
`)

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	write("uploads/2026/01/pic.png", buf.String())
	return root
}

func TestImportFromDirectory(t *testing.T) {
	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "import-admin", PasswordHash: "x"})
	dir := writeImportDir(t)
	dataDir := t.TempDir()

	result, err := importer.FromSource(context.Background(), gdb, dataDir, dir, false)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if result.Imported != 2 || result.Failed != 0 || result.Media != 1 {
		t.Fatalf("result = %+v", result)
	}
	var post model.Content
	if err := gdb.Where("path = ?", "/notes/first").First(&post).Error; err != nil {
		t.Fatalf("post: %v", err)
	}
	if post.Status != model.StatusPublished || post.PublishedAt == nil ||
		post.PublishedAt.UTC().Format("2006-01-02") != "2026-01-02" {
		t.Errorf("publish fields = %+v", post)
	}
	if !strings.Contains(post.HTML, "<p>正文第一段。</p>") {
		t.Errorf("html = %s", post.HTML)
	}
	var category model.Category
	if err := gdb.First(&category, *post.CategoryID).Error; err != nil || category.Name != "随笔" {
		t.Errorf("category = %+v (%v)", category, err)
	}
	tags, err := content.New(gdb).TagsFor(context.Background(), post.ID)
	if err != nil || len(tags) != 2 {
		t.Errorf("tags = %+v (%v)", tags, err)
	}
	var page model.Content
	if err := gdb.Where("path = ?", "/about").First(&page).Error; err != nil {
		t.Fatalf("page: %v", err)
	}
	if page.Kind != model.KindPage || page.Format != model.FormatMarkdown || page.Status != model.StatusDraft {
		t.Errorf("page = %+v", page)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "uploads/2026/01/pic.png")); err != nil {
		t.Error("upload not copied")
	}
	var mediaCount int64
	gdb.Model(&model.Media{}).Count(&mediaCount)
	if mediaCount != 1 {
		t.Errorf("media rows = %d", mediaCount)
	}

	// Re-import skips existing paths.
	result, err = importer.FromSource(context.Background(), gdb, dataDir, dir, false)
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if result.Skipped != 2 || result.Imported != 0 {
		t.Errorf("skip result = %+v", result)
	}

	// Overwrite updates instead of skipping.
	result, err = importer.FromSource(context.Background(), gdb, dataDir, dir, true)
	if err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if result.Imported != 2 || result.Skipped != 0 {
		t.Errorf("overwrite result = %+v", result)
	}
}

func TestImportZipAndFailures(t *testing.T) {
	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "zip-admin", PasswordHash: "x"})
	dir := writeImportDir(t)
	zipPath := filepath.Join(t.TempDir(), "import.zip")
	file, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	err = filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		dst, err := writer.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(dst, src)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	result, err := importer.FromSource(context.Background(), gdb, t.TempDir(), zipPath, false)
	if err != nil || result.Imported != 2 {
		t.Fatalf("zip import = %+v (%v)", result, err)
	}

	// A reserved path fails that file but not the whole run.
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "bad.md"), []byte(`---
title: "坏"
path: "/admin"
---
正文
`), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err = importer.FromSource(context.Background(), gdb, t.TempDir(), badDir, false)
	if err != nil {
		t.Fatalf("bad import: %v", err)
	}
	if result.Failed != 1 || len(result.Failures) != 1 {
		t.Errorf("failure report = %+v", result)
	}
}
