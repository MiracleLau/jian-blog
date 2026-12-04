package content_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/testutil"

	"gorm.io/gorm"
)

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func newFixture(t *testing.T) (*content.Store, *testClock, uint, *gorm.DB) {
	t.Helper()
	gdb := testutil.DB(t)
	user := model.User{Username: "admin", PasswordHash: "x"}
	if err := gdb.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	clock := &testClock{t: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
	return content.NewWithClock(gdb, clock.Now), clock, user.ID, gdb
}

func input(authorID uint, title, path, status string, publishedAt *time.Time) content.Input {
	return content.Input{
		Kind:        model.KindPost,
		Title:       title,
		Path:        path,
		Format:      model.FormatMarkdown,
		Text:        title + " 正文",
		Status:      status,
		AuthorID:    authorID,
		PublishedAt: publishedAt,
	}
}

func TestNormalizePath(t *testing.T) {
	slugs := map[string]string{
		"Hello World":  "hello-world",
		"  Go   博客 ":   "go-博客",
		"C++":          "c",
		"a/b":          "a-b",
		"Version 1.2.": "version-1.2",
	}
	for in, want := range slugs {
		if got := content.NormalizeSlug(in); got != want {
			t.Errorf("NormalizeSlug(%q) = %q, want %q", in, got, want)
		}
	}

	paths := map[string]string{
		"/Notes/Go 博客/": "/notes/go-博客",
		"//a//b":        "/a/b",
		"notes/hello":   "/notes/hello",
	}
	for in, want := range paths {
		got, err := content.NormalizePath(in)
		if err != nil {
			t.Errorf("NormalizePath(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("NormalizePath(%q) = %q, want %q", in, got, want)
		}
	}

	for _, in := range []string{"", "/", "/../x", "/admin", "/Category/x", "/feed.xml", "/covers/abc"} {
		if _, err := content.NormalizePath(in); err == nil {
			t.Errorf("NormalizePath(%q) accepted", in)
		}
	}
	if _, err := content.NormalizePath("/admin"); !errors.Is(err, content.ErrReservedPath) {
		t.Errorf("reserved path error = %v", err)
	}
}

func TestCreateListVisibilityAndPinned(t *testing.T) {
	store, clock, author, _ := newFixture(t)
	ctx := context.Background()
	now := clock.Now()
	past := now.Add(-time.Hour)
	future := now.Add(2 * time.Hour)

	if _, err := store.Create(ctx, input(author, "草稿", "/draft", model.StatusDraft, nil)); err != nil {
		t.Fatalf("create draft: %v", err)
	}
	published, err := store.Create(ctx, input(author, "已发布", "/published", model.StatusPublished, &past))
	if err != nil {
		t.Fatalf("create published: %v", err)
	}
	if _, err := store.Create(ctx, input(author, "定时", "/later", model.StatusScheduled, &future)); err != nil {
		t.Fatalf("create scheduled: %v", err)
	}
	pinned, err := store.Create(ctx, input(author, "置顶", "/pinned", model.StatusPublished, &past))
	if err != nil {
		t.Fatalf("create pinned: %v", err)
	}
	pinned.Pinned = true
	if _, err := store.Update(ctx, pinned.ID, content.Input{
		Kind: model.KindPost, Title: pinned.Title, Path: pinned.Path,
		Format: model.FormatMarkdown, Text: pinned.Text, Status: model.StatusPublished,
		AuthorID: author, Pinned: true,
	}); err != nil {
		t.Fatalf("pin: %v", err)
	}

	visible, err := store.List(ctx, content.ListFilter{PublishedOnly: true, PinnedFirst: true})
	if err != nil {
		t.Fatalf("list visible: %v", err)
	}
	if visible.Total != 2 {
		t.Fatalf("visible total = %d, want 2", visible.Total)
	}
	if visible.Items[0].Title != "置顶" {
		t.Errorf("first item = %q, want pinned", visible.Items[0].Title)
	}

	clock.Advance(3 * time.Hour)
	visible, err = store.List(ctx, content.ListFilter{PublishedOnly: true})
	if err != nil {
		t.Fatalf("list after schedule: %v", err)
	}
	if visible.Total != 3 {
		t.Errorf("visible after schedule = %d, want 3", visible.Total)
	}

	if found, err := store.PublishedByPath(ctx, "/published"); err != nil || found.ID != published.ID {
		t.Errorf("PublishedByPath: %v", err)
	}
	if _, err := store.PublishedByPath(ctx, "/draft"); !errors.Is(err, content.ErrNotFound) {
		t.Errorf("draft visible by path: %v", err)
	}

	if err := store.Delete(ctx, published.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get(ctx, published.ID); !errors.Is(err, content.ErrNotFound) {
		t.Errorf("deleted content still readable: %v", err)
	}
	visible, err = store.List(ctx, content.ListFilter{PublishedOnly: true})
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if visible.Total != 2 {
		t.Errorf("visible after delete = %d, want 2", visible.Total)
	}
}

func TestPathConflictsAndRedirects(t *testing.T) {
	store, clock, author, _ := newFixture(t)
	ctx := context.Background()
	past := clock.Now().Add(-time.Hour)

	first, err := store.Create(ctx, input(author, "Go 博客", "/notes/go", model.StatusPublished, &past))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := store.Create(ctx, input(author, "重复", "/notes/go", model.StatusDraft, nil)); !errors.Is(err, content.ErrPathInUse) {
		t.Errorf("duplicate path error = %v", err)
	}
	if _, err := store.Create(ctx, input(author, "保留", "/admin/x", model.StatusDraft, nil)); !errors.Is(err, content.ErrReservedPath) {
		t.Errorf("reserved path error = %v", err)
	}

	edit := input(author, "Go 博客", "/posts/go", model.StatusPublished, nil)
	if _, err := store.Update(ctx, first.ID, edit); err != nil {
		t.Fatalf("move path: %v", err)
	}
	redirect, err := store.RedirectFor(ctx, "/notes/go")
	if err != nil {
		t.Fatalf("redirect: %v", err)
	}
	if redirect.ToPath != "/posts/go" || redirect.Code != 301 {
		t.Errorf("redirect = %+v", redirect)
	}

	edit.Path = "/blog/go"
	if _, err := store.Update(ctx, first.ID, edit); err != nil {
		t.Fatalf("move path again: %v", err)
	}
	flattened, err := store.RedirectFor(ctx, "/notes/go")
	if err != nil {
		t.Fatalf("flattened redirect: %v", err)
	}
	if flattened.ToPath != "/blog/go" {
		t.Errorf("flattened redirect = %q, want /blog/go", flattened.ToPath)
	}
	if _, err := store.RedirectFor(ctx, "/posts/go"); err != nil {
		t.Errorf("second redirect missing: %v", err)
	}
	if _, err := store.Create(ctx, input(author, "占用旧地址", "/notes/go", model.StatusDraft, nil)); !errors.Is(err, content.ErrPathInUse) {
		t.Errorf("redirect source reusable: %v", err)
	}

	draft, err := store.Create(ctx, input(author, "草稿移动", "/draft-old", model.StatusDraft, nil))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	draftInput := input(author, "草稿移动", "/draft-new", model.StatusDraft, nil)
	if _, err := store.Update(ctx, draft.ID, draftInput); err != nil {
		t.Fatalf("move draft: %v", err)
	}
	if _, err := store.RedirectFor(ctx, "/draft-old"); !errors.Is(err, content.ErrNotFound) {
		t.Errorf("draft move wrote a redirect: %v", err)
	}
}

func TestTagsAndSearch(t *testing.T) {
	store, _, author, gdb := newFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()

	goTag := model.Tag{Name: "Go", Slug: "go", CreatedAt: now, UpdatedAt: now}
	sqliteTag := model.Tag{Name: "SQLite", Slug: "sqlite", CreatedAt: now, UpdatedAt: now}
	if err := gdb.Create(&goTag).Error; err != nil {
		t.Fatalf("create tag: %v", err)
	}
	if err := gdb.Create(&sqliteTag).Error; err != nil {
		t.Fatalf("create tag: %v", err)
	}

	first := input(author, "Go 与 SQLite", "/a", model.StatusDraft, nil)
	first.Text = "关于 Go 与 SQLite 的中文搜索内容"
	first.TagIDs = []uint{goTag.ID}
	firstRow, err := store.Create(ctx, first)
	if err != nil {
		t.Fatalf("create tagged: %v", err)
	}
	second := input(author, "只属于 SQLite", "/b", model.StatusDraft, nil)
	second.TagIDs = []uint{sqliteTag.ID}
	if _, err := store.Create(ctx, second); err != nil {
		t.Fatalf("create tagged: %v", err)
	}

	result, err := store.List(ctx, content.ListFilter{TagID: &goTag.ID})
	if err != nil || result.Total != 1 {
		t.Fatalf("tag filter = %d (%v)", result.Total, err)
	}
	result, err = store.List(ctx, content.ListFilter{Query: "中文搜索"})
	if err != nil || result.Total != 1 {
		t.Fatalf("Chinese search = %d (%v)", result.Total, err)
	}
	result, err = store.List(ctx, content.ListFilter{Query: "SQLite"})
	if err != nil || result.Total != 2 {
		t.Fatalf("text search = %d (%v)", result.Total, err)
	}

	first.TagIDs = []uint{sqliteTag.ID}
	first.Text = "切换标签后的正文"
	first.Title = "切换标签"
	first.Path = "/a"
	if _, err := store.Update(ctx, firstRow.ID, first); err != nil {
		t.Fatalf("replace tags: %v", err)
	}
	result, _ = store.List(ctx, content.ListFilter{TagID: &goTag.ID})
	if result.Total != 0 {
		t.Errorf("old tag still linked: %d", result.Total)
	}
	result, _ = store.List(ctx, content.ListFilter{TagID: &sqliteTag.ID})
	if result.Total != 2 {
		t.Errorf("sqlite tag total = %d, want 2", result.Total)
	}
}

func TestHTMLFormatOnlyForPages(t *testing.T) {
	store, _, author, _ := newFixture(t)
	ctx := context.Background()

	page, err := store.Create(ctx, content.Input{
		Kind: model.KindPage, Title: "自定义页面", Path: "/custom",
		Format: model.FormatHTML, Markdown: "<p>原始</p>", HTML: "<p>原始</p>",
		Status: model.StatusDraft, AuthorID: author,
	})
	if err != nil {
		t.Fatalf("create html page: %v", err)
	}
	if page.Format != model.FormatHTML || page.HTML != "<p>原始</p>" {
		t.Fatalf("page = %+v", page)
	}
	if _, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "文章", Path: "/html-post",
		Format: model.FormatHTML, AuthorID: author,
	}); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("html post error = %v", err)
	}
}

func TestValidation(t *testing.T) {
	store, clock, author, _ := newFixture(t)
	ctx := context.Background()

	if _, err := store.Create(ctx, input(author, "", "/x", model.StatusDraft, nil)); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("empty title error = %v", err)
	}
	future := clock.Now().Add(-time.Minute)
	if _, err := store.Create(ctx, input(author, "定时", "/s", model.StatusScheduled, &future)); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("past scheduled error = %v", err)
	}
	if _, err := store.Create(ctx, content.Input{Kind: "other", Title: "x", Format: model.FormatMarkdown, AuthorID: author}); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("unknown kind error = %v", err)
	}
	if _, err := store.Get(ctx, 999); !errors.Is(err, content.ErrNotFound) {
		t.Errorf("missing content error = %v", err)
	}
}
