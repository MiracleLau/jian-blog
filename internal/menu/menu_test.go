package menu_test

import (
	"context"
	"testing"

	"myblog/internal/menu"
	"myblog/internal/testutil"
)

func TestSaveAndList(t *testing.T) {
	store := menu.New(testutil.DB(t))
	ctx := context.Background()

	err := store.Save(ctx, "primary", "主导航", []menu.Input{
		{Title: "首页", URL: "/"},
		{Title: "关于", URL: "/about"},
		{Title: "GitHub", URL: "https://github.com/"},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	items, err := store.List(ctx, "primary")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 3 || items[1].Title != "关于" || items[2].URL != "https://github.com/" {
		t.Errorf("items = %+v", items)
	}

	// Saving again replaces the previous items.
	if err := store.Save(ctx, "primary", "主导航", []menu.Input{
		{Title: "归档", URL: "/archive"},
		{Title: "2026", URL: "/archive/2026", Depth: 1},
		{Title: "笔记", URL: "/notes", Depth: 1},
	}); err != nil {
		t.Fatalf("resave: %v", err)
	}
	items, _ = store.List(ctx, "primary")
	if len(items) != 3 || items[0].Title != "归档" {
		t.Errorf("replaced items = %+v", items)
	}
	tree, err := store.Tree(ctx, "primary")
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	if len(tree) != 1 || len(tree[0].Children) != 2 || tree[0].Children[1].Title != "笔记" {
		t.Errorf("tree = %+v", tree)
	}
}

func TestRejectsUnsafeLinks(t *testing.T) {
	store := menu.New(testutil.DB(t))
	err := store.Save(context.Background(), "footer", "页脚", []menu.Input{
		{Title: "坏链接", URL: "javascript:alert(1)"},
	})
	if err == nil {
		t.Fatal("javascript URL accepted")
	}
}
