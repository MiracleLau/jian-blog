package importer_test

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"myblog/internal/backup"
	"myblog/internal/content"
	"myblog/internal/importer"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestExportImportRoundTrip(t *testing.T) {
	source := testutil.DB(t)
	source.Create(&model.User{Username: "export-src", PasswordHash: "x"})
	store := content.New(source)
	ctx := context.Background()
	category, err := store.ResolveCategory(ctx, "生活")
	if err != nil {
		t.Fatal(err)
	}
	tagIDs, err := store.ResolveTags(ctx, []string{"日常", "记录"})
	if err != nil {
		t.Fatal(err)
	}
	published := "2026-02-03T04:05:06Z"
	post, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "往返文章", Path: "/roundtrip",
		Format: model.FormatMarkdown, Markdown: "正文\n\n![/uploads/2026/01/rt.png](/uploads/2026/01/rt.png)",
		Status: model.StatusPublished, PublishedAt: mustTime(t, published),
		CategoryID: category, SetCategory: true, TagIDs: tagIDs, AuthorID: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = post
	if _, err := store.Create(ctx, content.Input{
		Kind: model.KindPage, Title: "往返页面", Path: "/roundtrip-page",
		Format: model.FormatMarkdown, Markdown: "页面正文", Status: model.StatusDraft, AuthorID: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, content.Input{
		Kind: model.KindPage, Title: "HTML 页面", Path: "/roundtrip-html",
		Format: model.FormatHTML, Markdown: `<p>原始 HTML</p>`, HTML: `<p>原始 HTML</p>`,
		Status: model.StatusDraft, AuthorID: 1,
	}); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{G: 255, A: 255})
	target := filepath.Join(dataDir, "uploads/2026/01/rt.png")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	file.Close()

	exportPath := filepath.Join(t.TempDir(), "export.zip")
	if err := backup.ExportMarkdown(ctx, source, dataDir, exportPath); err != nil {
		t.Fatalf("export: %v", err)
	}

	targetDB := testutil.DB(t)
	targetDB.Create(&model.User{Username: "import-dst", PasswordHash: "x"})
	targetData := t.TempDir()
	result, err := importer.FromSource(ctx, targetDB, targetData, exportPath, false)
	if err != nil {
		t.Fatalf("import: %v (report %+v)", err, result)
	}
	if result.Imported != 3 || result.Failed != 0 || result.Media != 1 {
		t.Fatalf("roundtrip result = %+v", result)
	}

	var imported model.Content
	if err := targetDB.Where("path = ?", "/roundtrip").First(&imported).Error; err != nil {
		t.Fatal(err)
	}
	if imported.Title != "往返文章" || imported.Status != model.StatusPublished {
		t.Errorf("imported = %+v", imported)
	}
	if imported.PublishedAt == nil || imported.PublishedAt.UTC().Format("2006-01-02") != "2026-02-03" {
		t.Errorf("date = %v", imported.PublishedAt)
	}
	var importedCategory model.Category
	if err := targetDB.First(&importedCategory, *imported.CategoryID).Error; err != nil || importedCategory.Name != "生活" {
		t.Errorf("category = %+v (%v)", importedCategory, err)
	}
	tags, err := content.New(targetDB).TagsFor(ctx, imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	sort.Strings(names)
	if len(names) != 2 || names[0] != "日常" || names[1] != "记录" {
		t.Errorf("tags = %v", names)
	}
	if _, err := os.Stat(filepath.Join(targetData, "uploads/2026/01/rt.png")); err != nil {
		t.Error("roundtrip upload missing")
	}
	var page model.Content
	if err := targetDB.Where("path = ?", "/roundtrip-page").First(&page).Error; err != nil {
		t.Fatal(err)
	}
	if page.Format != model.FormatMarkdown || !strings.Contains(page.Markdown, "页面正文") {
		t.Errorf("block page = %+v", page)
	}
	var htmlPage model.Content
	if err := targetDB.Where("path = ?", "/roundtrip-html").First(&htmlPage).Error; err != nil {
		t.Fatal(err)
	}
	if htmlPage.Format != model.FormatHTML || !strings.Contains(htmlPage.Markdown, "<p>原始 HTML</p>") {
		t.Errorf("html page = %+v", htmlPage)
	}
}

func mustTime(t *testing.T, value string) *time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return &parsed
}
