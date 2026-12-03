package content_test

import (
	"context"
	"testing"

	"myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestRevisionRetention(t *testing.T) {
	gdb := testutil.DB(t)
	store := content.New(gdb)
	ctx := context.Background()
	gdb.Create(&model.User{Username: "rev-admin", PasswordHash: "x"})
	item, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "标题", Path: "/rev", Format: model.FormatMarkdown,
		Status: model.StatusDraft, AuthorID: 1,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < 25; i++ {
		if err := store.SaveRevision(ctx, model.Revision{
			ContentID: item.ID, Title: "标题", Format: model.FormatMarkdown,
			Markdown: "版本",
		}, 20); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	items, err := store.Revisions(ctx, item.ID, 100)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 20 {
		t.Errorf("revisions = %d, want 20", len(items))
	}
	var total int64
	gdb.Model(&model.Revision{}).Where("content_id = ?", item.ID).Count(&total)
	if total != 20 {
		t.Errorf("stored revisions = %d", total)
	}
}
