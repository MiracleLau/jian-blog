package widget_test

import (
	"context"
	"testing"

	"myblog/internal/testutil"
	"myblog/internal/widget"
)

func TestCreateMoveToggleDelete(t *testing.T) {
	store := widget.New(testutil.DB(t))
	ctx := context.Background()

	first, err := store.Create(ctx, widget.Widget{Area: "sidebar", Type: "recent_posts"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	second, err := store.Create(ctx, widget.Widget{Area: "sidebar", Type: "categories", Title: "分类"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if first.Sort >= second.Sort {
		t.Errorf("sort order = %d, %d", first.Sort, second.Sort)
	}

	if err := store.Move(ctx, second.ID, -1); err != nil {
		t.Fatalf("move: %v", err)
	}
	items, err := store.List(ctx, false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 2 || items[0].ID != second.ID {
		t.Errorf("after move = %+v", items)
	}

	if err := store.SetEnabled(ctx, second.ID, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	enabled, err := store.List(ctx, true)
	if err != nil {
		t.Fatalf("list enabled: %v", err)
	}
	if len(enabled) != 1 || enabled[0].ID != first.ID {
		t.Errorf("enabled = %+v", enabled)
	}

	if err := store.Delete(ctx, first.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	items, _ = store.List(ctx, false)
	if len(items) != 1 {
		t.Errorf("after delete = %+v", items)
	}
}
