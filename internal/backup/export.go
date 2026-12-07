package backup

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"myblog/internal/model"

	"gorm.io/gorm"
)

// ExportMarkdown writes every content row as a Markdown file with front
// matter, and all uploads.
func ExportMarkdown(ctx context.Context, gdb *gorm.DB, dataDir, outPath string) error {
	var items []model.Content
	if err := gdb.WithContext(ctx).Order("path").Find(&items).Error; err != nil {
		return err
	}
	file, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)
	closeAll := func(err error) error {
		_ = writer.Close()
		_ = file.Close()
		if err != nil {
			_ = os.Remove(outPath)
		}
		return err
	}

	for _, item := range items {
		name := strings.TrimPrefix(filepath.ToSlash(item.Path), "/")
		if name == "" {
			name = "index"
		}
		name = strings.TrimSuffix(name, "/") + ".md"
		if err := addBytes(writer, name, []byte(frontMatter(ctx, gdb, item))); err != nil {
			return closeAll(err)
		}
	}
	uploads := filepath.Join(dataDir, "uploads")
	if err := filepath.Walk(uploads, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		return addFile(writer, filepath.ToSlash(relative), path)
	}); err != nil && !os.IsNotExist(err) {
		return closeAll(err)
	}
	return closeAll(nil)
}

func frontMatter(ctx context.Context, gdb *gorm.DB, item model.Content) string {
	var category model.Category
	if item.CategoryID != nil {
		gdb.WithContext(ctx).First(&category, *item.CategoryID)
	}
	var tags []model.Tag
	gdb.WithContext(ctx).
		Joins("JOIN content_tags ON content_tags.tag_id = tags.id").
		Where("content_tags.content_id = ?", item.ID).
		Order("tags.name").Find(&tags)
	tagNames := make([]string, 0, len(tags))
	for _, tag := range tags {
		tagNames = append(tagNames, fmt.Sprintf("%q", tag.Name))
	}
	date := item.CreatedAt.UTC().Format("2006-01-02T15:04:05Z")
	if item.PublishedAt != nil {
		date = item.PublishedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %q\n", item.Title)
	fmt.Fprintf(&b, "path: %q\n", item.Path)
	fmt.Fprintf(&b, "kind: %s\n", item.Kind)
	fmt.Fprintf(&b, "status: %s\n", item.Status)
	fmt.Fprintf(&b, "date: %s\n", date)
	fmt.Fprintf(&b, "format: %s\n", item.Format)
	visibility := item.Visibility
	if visibility == "" {
		visibility = model.VisibilityPublic
	}
	fmt.Fprintf(&b, "visibility: %s\n", visibility)
	if item.Visibility == model.VisibilityPassword && item.PasswordHash != "" {
		fmt.Fprintf(&b, "password_hash: %q\n", item.PasswordHash)
	}
	if category.Name != "" {
		fmt.Fprintf(&b, "category: %q\n", category.Name)
	}
	if len(tagNames) > 0 {
		fmt.Fprintf(&b, "tags: [%s]\n", strings.Join(tagNames, ", "))
	}
	b.WriteString("---\n\n")
	b.WriteString(item.Markdown)
	if !strings.HasSuffix(item.Markdown, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

func addBytes(writer *zip.Writer, name string, body []byte) error {
	dst, err := writer.Create(name)
	if err != nil {
		return err
	}
	_, err = dst.Write(body)
	return err
}
