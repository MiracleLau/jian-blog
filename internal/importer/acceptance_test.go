package importer_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"myblog/internal/importer"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

// TestImportTwentyPostsTenImages mirrors the P3 acceptance scenario.
func TestImportTwentyPostsTenImages(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 10; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 3, 3))
		img.Set(0, 0, color.RGBA{R: uint8(i * 20), G: 120, B: 80, A: 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "uploads", fmt.Sprintf("pic-%02d.png", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 20; i++ {
		status := "published"
		if i%7 == 0 {
			status = "draft"
		}
		body := fmt.Sprintf(`---
title: "批量文章 %02d"
path: "/batch/%02d"
kind: post
status: %s
date: 2026-03-%02dT08:00:00Z
format: markdown
category: "分类%d"
tags: ["标签%d", "批量"]
---

正文 %02d

![图](/uploads/pic-%02d.png)
`, i, i, status, i%28+1, i%3, i%4, i, i%10)
		path := filepath.Join(root, "batch", fmt.Sprintf("%02d.md", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "batch-admin", PasswordHash: "x"})
	dataDir := t.TempDir()
	result, err := importer.FromSource(context.Background(), gdb, dataDir, root, false)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if result.Imported != 20 || result.Failed != 0 || result.Media != 10 {
		t.Fatalf("result = %+v", result)
	}
	var contents int64
	gdb.Model(&model.Content{}).Count(&contents)
	if contents != 20 {
		t.Errorf("contents = %d", contents)
	}
	var media int64
	gdb.Model(&model.Media{}).Count(&media)
	if media != 10 {
		t.Errorf("media = %d", media)
	}
	var sample model.Content
	if err := gdb.Where("path = ?", "/batch/01").First(&sample).Error; err != nil {
		t.Fatal(err)
	}
	if sample.Title != "批量文章 01" || sample.Status != model.StatusPublished ||
		sample.PublishedAt == nil || sample.PublishedAt.UTC().Format("2006-01-02") != "2026-03-02" {
		t.Errorf("sample = %+v", sample)
	}
	var categories, tags int64
	gdb.Model(&model.Category{}).Count(&categories)
	gdb.Model(&model.Tag{}).Count(&tags)
	if categories != 3 || tags != 5 {
		t.Errorf("taxonomy = %d categories, %d tags", categories, tags)
	}
}
