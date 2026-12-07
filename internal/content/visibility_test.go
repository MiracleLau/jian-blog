package content_test

import (
	"context"
	"errors"
	"testing"

	"myblog/internal/content"
	"myblog/internal/model"
)

func TestVisibilityFiltersAndPreserves(t *testing.T) {
	store, clock, author, _ := newFixture(t)
	ctx := context.Background()
	past := clock.Now().Add(-1)

	if _, err := store.Create(ctx, input(author, "公开", "/public", model.StatusPublished, &past)); err != nil {
		t.Fatalf("create public: %v", err)
	}
	passwordInput := input(author, "密码", "/password", model.StatusPublished, &past)
	passwordInput.Visibility = model.VisibilityPassword
	passwordInput.PasswordHash = "hash"
	password, err := store.Create(ctx, passwordInput)
	if err != nil {
		t.Fatalf("create password: %v", err)
	}
	privateInput := input(author, "私密", "/private", model.StatusPublished, &past)
	privateInput.Visibility = model.VisibilityPrivate
	if _, err := store.Create(ctx, privateInput); err != nil {
		t.Fatalf("create private: %v", err)
	}
	missingHash := input(author, "缺密码", "/missing", model.StatusPublished, &past)
	missingHash.Visibility = model.VisibilityPassword
	if _, err := store.Create(ctx, missingHash); !errors.Is(err, content.ErrInvalidInput) {
		t.Fatalf("password without hash error = %v", err)
	}

	list, err := store.List(ctx, content.ListFilter{PublishedOnly: true})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list.Total != 1 || list.Items[0].Path != "/public" {
		t.Errorf("public list = %+v", list)
	}

	for _, path := range []string{"/password", "/private"} {
		if _, err := store.PublishedByPath(ctx, path); err != nil {
			t.Errorf("PublishedByPath(%s): %v", path, err)
		}
	}

	edit := input(author, "密码", "/password", model.StatusPublished, &past)
	if _, err := store.Update(ctx, password.ID, edit); err != nil {
		t.Fatalf("update: %v", err)
	}
	kept, err := store.Get(ctx, password.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if kept.Visibility != model.VisibilityPassword || kept.PasswordHash != "hash" {
		t.Errorf("update reset visibility: %+v", kept)
	}
}
