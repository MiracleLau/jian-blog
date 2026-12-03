package content_test

import (
	"context"
	"errors"
	"testing"

	"myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func newCategoryStore(t *testing.T) (*content.Store, uint) {
	t.Helper()
	gdb := testutil.DB(t)
	gdb.Create(&model.User{Username: "cat-admin", PasswordHash: "x"})
	return content.New(gdb), 1
}

func TestCategoryCRUDAndTree(t *testing.T) {
	ctx := context.Background()
	store, author := newCategoryStore(t)
	parent, err := store.CreateCategory(ctx, content.CategoryInput{Name: "技术"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateCategory(ctx, content.CategoryInput{Name: "Go", ParentID: &parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if child.Slug != "go" || child.ParentID == nil || *child.ParentID != parent.ID {
		t.Errorf("child = %+v", child)
	}
	if _, err := store.CreateCategory(ctx, content.CategoryInput{Name: "重复", Slug: "go"}); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("duplicate slug = %v", err)
	}
	if _, err := store.CreateCategory(ctx, content.CategoryInput{Name: "孤儿", ParentID: ptr(uint(999))}); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("missing parent = %v", err)
	}

	post, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "子分类文章", Path: "/cat-post", Format: model.FormatMarkdown,
		Status: model.StatusPublished, AuthorID: author, CategoryID: &child.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if post.CategoryID == nil || *post.CategoryID != child.ID {
		t.Errorf("post category = %v", post.CategoryID)
	}

	tree, err := store.CategoryTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || tree[0].Name != "技术" || tree[0].Depth != 0 || tree[1].Name != "Go" || tree[1].Depth != 1 {
		t.Fatalf("tree = %+v", tree)
	}
	if tree[1].PostCount != 1 || tree[0].PostCount != 0 {
		t.Errorf("counts = %d, %d", tree[0].PostCount, tree[1].PostCount)
	}

	ids, err := store.CategoryDescendants(ctx, parent.ID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("descendants = %v (%v)", ids, err)
	}
	result, err := store.List(ctx, content.ListFilter{
		Kind: model.KindPost, CategoryIDs: ids, PublishedOnly: true, Page: 1, PerPage: 10,
	})
	if err != nil || result.Total != 1 {
		t.Errorf("parent archive = %d (%v)", result.Total, err)
	}

	if _, err := store.UpdateCategory(ctx, parent.ID, content.CategoryInput{Name: "技术", ParentID: &child.ID}); !errors.Is(err, content.ErrInvalidInput) {
		t.Errorf("cycle update = %v", err)
	}
	if _, err := store.UpdateCategory(ctx, child.ID, content.CategoryInput{Name: "Golang", Slug: "golang"}); err != nil {
		t.Errorf("rename = %v", err)
	}
}

func TestDeleteCategoryMovesChildrenAndPosts(t *testing.T) {
	ctx := context.Background()
	store, author := newCategoryStore(t)
	root, _ := store.CreateCategory(ctx, content.CategoryInput{Name: "根"})
	mid, _ := store.CreateCategory(ctx, content.CategoryInput{Name: "中间", ParentID: &root.ID})
	leaf, _ := store.CreateCategory(ctx, content.CategoryInput{Name: "叶子", ParentID: &mid.ID})
	post, err := store.Create(ctx, content.Input{
		Kind: model.KindPost, Title: "文章", Path: "/del-cat", Format: model.FormatMarkdown,
		Status: model.StatusDraft, AuthorID: author, CategoryID: &mid.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteCategory(ctx, mid.ID); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Get(ctx, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.CategoryID == nil || *updated.CategoryID != root.ID {
		t.Errorf("post category after delete = %v", updated.CategoryID)
	}
	tree, err := store.CategoryTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var moved *content.CategoryNode
	for i := range tree {
		if tree[i].ID == leaf.ID {
			moved = &tree[i]
		}
	}
	if moved == nil || moved.ParentID == nil || *moved.ParentID != root.ID {
		t.Errorf("child parent after delete = %+v", moved)
	}
	if err := store.DeleteCategory(ctx, 9999); !errors.Is(err, content.ErrNotFound) {
		t.Errorf("missing delete = %v", err)
	}
}

func ptr[T any](value T) *T { return &value }
