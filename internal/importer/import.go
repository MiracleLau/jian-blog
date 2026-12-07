// Package importer reads a Markdown export (a directory or zip produced by
// the backup export format) into the database and uploads.
package importer

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"myblog/internal/content"
	"myblog/internal/media"
	"myblog/internal/model"
	"myblog/internal/render"

	"gorm.io/gorm"
)

const dateLayout = "2006-01-02T15:04:05Z"

// Result summarizes one import run.
type Result struct {
	Imported int
	Skipped  int
	Failed   int
	Media    int
	Reasons  map[string]int // reason -> count
	Failures []string       // file: message
}

// FromSource imports from a directory or zip. overwrite updates content rows
// whose path already exists; otherwise they are skipped.
func FromSource(ctx context.Context, gdb *gorm.DB, dataDir, source string, overwrite bool) (*Result, error) {
	dir, cleanup, err := materialize(source)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	var author model.User
	if err := gdb.WithContext(ctx).Order("id").First(&author).Error; err != nil {
		return nil, fmt.Errorf("需要至少一个用户来作为作者: %w", err)
	}

	result := &Result{Reasons: make(map[string]int)}
	store := content.New(gdb)

	var files []string
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			return nil
		}
		files = append(files, path)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("扫描导入目录: %w", err)
	}
	sort.Strings(files)

	for _, path := range files {
		if !result.importContent(ctx, store, dir, path, author, overwrite) {
			result.Failed++
		}
	}
	count, err := result.importUploads(ctx, gdb, filepath.Join(dir, "uploads"), dataDir)
	if err != nil {
		return result, err
	}
	result.Media = count
	return result, nil
}

// materialize returns a directory to read from. A zip is extracted to a
// temporary directory; a directory is returned as-is.
func materialize(source string) (string, func(), error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", func() {}, err
	}
	if info.IsDir() {
		return source, func() {}, nil
	}
	reader, err := zip.OpenReader(source)
	if err != nil {
		return "", func() {}, fmt.Errorf("打开 %s: %w", source, err)
	}
	tmp, err := os.MkdirTemp("", "myblog-import-")
	if err != nil {
		return "", func() {}, err
	}
	closeAndRemove := func() {
		_ = reader.Close()
		_ = os.RemoveAll(tmp)
	}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(tmp, filepath.FromSlash(file.Name))
		if !strings.HasPrefix(target, filepath.Clean(tmp)+string(os.PathSeparator)) {
			closeAndRemove()
			return "", func() {}, fmt.Errorf("压缩包含不安全路径 %q", file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			closeAndRemove()
			return "", func() {}, err
		}
		if err := copyZipFile(file, target); err != nil {
			closeAndRemove()
			return "", func() {}, err
		}
	}
	_ = reader.Close()
	return tmp, func() { _ = os.RemoveAll(tmp) }, nil
}

func copyZipFile(file *zip.File, target string) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func (result *Result) importContent(ctx context.Context, store *content.Store, root, path string, author model.User, overwrite bool) bool {
	fail := func(reason string) bool {
		result.Reasons[reason]++
		result.Failures = append(result.Failures, filepath.Base(path)+": "+reason)
		return false
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return fail("读取失败: " + err.Error())
	}
	front, body := splitFrontMatter(string(raw))
	meta, err := parseFrontMatter(front)
	if err != nil {
		return fail("front matter 解析失败: " + err.Error())
	}

	kind := meta["kind"]
	if kind != model.KindPage {
		kind = model.KindPost
	}
	pathValue := strings.TrimSpace(meta["path"])
	if pathValue == "" {
		if rel, relErr := filepath.Rel(root, path); relErr == nil {
			pathValue = strings.TrimSuffix(filepath.ToSlash(rel), ".md")
		} else {
			pathValue = strings.TrimSuffix(filepath.Base(path), ".md")
		}
	}
	title := strings.TrimSpace(meta["title"])
	if title == "" {
		title = filepath.Base(path)
	}
	status := meta["status"]
	if status != model.StatusPublished && status != model.StatusScheduled {
		status = model.StatusDraft
	}

	var publishedAt *time.Time
	if date := strings.TrimSpace(meta["date"]); date != "" {
		if parsed, parseErr := time.Parse(dateLayout, date); parseErr == nil {
			value := parsed.UTC()
			publishedAt = &value
		}
	}

	format := model.FormatMarkdown
	if kind == model.KindPage && strings.TrimSpace(meta["format"]) == model.FormatHTML {
		format = model.FormatHTML
	}
	in := content.Input{
		Kind: kind, Title: title, Path: pathValue, Format: format,
		Markdown: body,
		Status:   status, PublishedAt: publishedAt, AuthorID: author.ID,
		Visibility:   meta["visibility"],
		PasswordHash: meta["password_hash"],
	}
	if format == model.FormatHTML {
		in.HTML = body
		in.Text = render.PlainText(body)
	} else {
		derived, err := render.Markdown(body)
		if err != nil {
			return fail("Markdown 渲染失败: " + err.Error())
		}
		in.HTML, in.Text, in.TOCJSON = derived.HTML, derived.Text, derived.TOCJSON
	}

	if category := strings.TrimSpace(meta["category"]); category != "" {
		id, resolveErr := store.ResolveCategory(ctx, category)
		if resolveErr != nil {
			return fail("分类失败: " + resolveErr.Error())
		}
		in.CategoryID = id
		in.SetCategory = true
	}
	if names := splitTags(meta["tags"]); len(names) > 0 {
		ids, resolveErr := store.ResolveTags(ctx, names)
		if resolveErr != nil {
			return fail("标签失败: " + resolveErr.Error())
		}
		in.TagIDs = ids
	}

	existing, lookupErr := store.GetByPath(ctx, pathValue)
	switch {
	case lookupErr == nil && !overwrite:
		result.Reasons["路径已存在，跳过"]++
		result.Skipped++
		return true
	case lookupErr == nil:
		if _, updateErr := store.Update(ctx, existing.ID, in); updateErr != nil {
			return fail("更新失败: " + updateErr.Error())
		}
		result.Reasons["覆盖更新"]++
		result.Imported++
		return true
	case !errors.Is(lookupErr, content.ErrNotFound):
		return fail("查询失败: " + lookupErr.Error())
	}
	if _, createErr := store.Create(ctx, in); createErr != nil {
		return fail("创建失败: " + createErr.Error())
	}
	result.Imported++
	return true
}

func (result *Result) importUploads(ctx context.Context, gdb *gorm.DB, srcDir, dataDir string) (int, error) {
	if _, err := os.Stat(srcDir); err != nil {
		return 0, nil
	}
	store := media.New(gdb, filepath.Join(dataDir, "uploads"))
	count := 0
	err := filepath.WalkDir(srcDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if err := store.ImportFile(ctx, path, "/uploads/"+filepath.ToSlash(rel), entry.Name()); err != nil {
			result.Reasons["媒体跳过: "+err.Error()]++
			return nil
		}
		count++
		return nil
	})
	return count, err
}
