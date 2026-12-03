package media_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"myblog/internal/media"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestSaveImage(t *testing.T) {
	gdb := testutil.DB(t)
	dir := t.TempDir()
	store := media.New(gdb, dir)

	item, err := store.Save(context.Background(), pngBytes(t, 800, 600), "a.png")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if item.Width != 800 || item.Height != 600 || item.MIME != "image/png" {
		t.Errorf("media = %+v", item)
	}
	if item.Path == item.ThumbPath {
		t.Error("large image did not get a thumbnail")
	}
	for _, urlPath := range []string{item.Path, item.ThumbPath} {
		file := filepath.Join(dir, filepath.FromSlash(urlPath[len("/uploads/"):]))
		if _, err := os.Stat(file); err != nil {
			t.Errorf("stored file %s: %v", urlPath, err)
		}
	}

	again, err := store.Save(context.Background(), pngBytes(t, 800, 600), "b.png")
	if err != nil {
		t.Fatalf("save duplicate: %v", err)
	}
	if again.ID != item.ID {
		t.Error("identical bytes created a second row")
	}
}

func TestRejectsNonImagesAndOversize(t *testing.T) {
	store := media.New(testutil.DB(t), t.TempDir())
	if _, err := store.Save(context.Background(), []byte("<svg onload=alert(1)>"), "x.svg"); err != media.ErrUnsupported {
		t.Errorf("svg error = %v", err)
	}
	if _, err := store.Save(context.Background(), make([]byte, media.MaxSize+1), "big.jpg"); err != media.ErrTooLarge {
		t.Errorf("oversize error = %v", err)
	}
}

func TestDeleteAndReferenceGuard(t *testing.T) {
	gdb := testutil.DB(t)
	dir := t.TempDir()
	store := media.New(gdb, dir)
	ctx := context.Background()
	first, err := store.Save(ctx, pngBytes(t, 200, 100), "unused.png")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(ctx, pngBytes(t, 300, 100), "used.png")
	if err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.User{Username: "media-admin", PasswordHash: "x"})
	if err := gdb.Create(&model.Content{
		Kind: model.KindPost, Title: "引用", Path: "/media-ref",
		Format: model.FormatMarkdown, Markdown: "![图](" + second.Path + ")",
		Status: model.StatusDraft, AuthorID: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}

	if used, err := store.InUse(ctx, second.Path); err != nil || !used {
		t.Errorf("InUse = %v (%v)", used, err)
	}
	if err := store.Delete(ctx, second.ID); err != media.ErrInUse {
		t.Errorf("delete referenced = %v, want ErrInUse", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(second.Path[len("/uploads/"):]))); err != nil {
		t.Error("referenced file removed")
	}

	if err := store.Delete(ctx, first.ID); err != nil {
		t.Fatalf("delete unused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(first.Path[len("/uploads/"):]))); !os.IsNotExist(err) {
		t.Error("file still exists after delete")
	}
	if err := store.Delete(ctx, first.ID); err != media.ErrNotFound {
		t.Errorf("second delete = %v", err)
	}
}

func TestListPagination(t *testing.T) {
	gdb := testutil.DB(t)
	store := media.New(gdb, t.TempDir())
	now := time.Now().UTC()
	for i := 0; i < 45; i++ {
		if err := gdb.Create(&model.Media{
			Path: "/uploads/p" + strconv.Itoa(i) + ".png", MIME: "image/png",
			OriginalName: "p.png", CreatedAt: now.Add(time.Duration(i) * time.Second),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := store.List(context.Background(), 2, 20)
	if err != nil || total != 45 || len(items) != 20 {
		t.Fatalf("page 2 = %d items, total %d (%v)", len(items), total, err)
	}
	if items[0].Path != "/uploads/p24.png" {
		t.Errorf("first item = %s", items[0].Path)
	}
	items, _, _ = store.List(context.Background(), 3, 20)
	if len(items) != 5 {
		t.Errorf("last page = %d", len(items))
	}
}

func TestOrphansAndDeleteOrphans(t *testing.T) {
	gdb := testutil.DB(t)
	dir := t.TempDir()
	store := media.New(gdb, dir)
	ctx := context.Background()

	used, err := store.Save(ctx, pngBytes(t, 200, 100), "used.png")
	if err != nil {
		t.Fatal(err)
	}
	optioned, err := store.Save(ctx, pngBytes(t, 240, 100), "option.png")
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := store.Save(ctx, pngBytes(t, 280, 100), "orphan.png")
	if err != nil {
		t.Fatal(err)
	}
	revised, err := store.Save(ctx, pngBytes(t, 300, 100), "revised.png")
	if err != nil {
		t.Fatal(err)
	}
	author := model.User{Username: "orphan-admin", PasswordHash: "x"}
	if err := gdb.Create(&author).Error; err != nil {
		t.Fatal(err)
	}
	content := model.Content{
		Kind: model.KindPost, Title: "引用", Path: "/orphan-ref",
		Format: model.FormatMarkdown, Markdown: "![图](" + used.Path + ")",
		Status: model.StatusDraft, AuthorID: author.ID,
	}
	if err := gdb.Create(&content).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.Revision{
		ContentID: content.ID, Format: model.FormatMarkdown,
		Markdown: "![旧图](" + revised.Path + ")", CreatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Table("theme_options").Create(map[string]any{
		"theme": "default", "key": "logo", "value": optioned.Path, "updated_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}

	items, err := store.Orphans(ctx)
	if err != nil {
		t.Fatalf("orphans: %v", err)
	}
	if len(items) != 1 || items[0].ID != orphan.ID {
		t.Fatalf("orphans = %+v", items)
	}

	deleted, err := store.DeleteOrphans(ctx)
	if err != nil || deleted != 1 {
		t.Fatalf("delete orphans = %d, %v", deleted, err)
	}
	var count int64
	gdb.Model(&model.Media{}).Count(&count)
	if count != 3 {
		t.Errorf("remaining = %d", count)
	}
	file := filepath.Join(dir, filepath.FromSlash(orphan.Path[len("/uploads/"):]))
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("orphan file still exists")
	}
}
