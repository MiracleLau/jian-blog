package options_test

import (
	"context"
	"testing"

	"myblog/internal/options"
	"myblog/internal/testutil"
	"myblog/internal/theme"
)

func defs() map[string]theme.Option {
	min := 1.0
	max := 9.0
	return map[string]theme.Option{
		"accent": {Type: "color", Label: "强调色", Default: "#416B5B"},
		"layout": {Type: "select", Label: "布局", Default: "list",
			Choices: []theme.Choice{{Value: "list"}}},
		"count": {Type: "number", Label: "数量", Default: int64(3), Min: &min, Max: &max},
		"show":  {Type: "checkbox", Label: "显示", Default: true},
		"intro": {Type: "text", Label: "介绍", Default: ""},
		"photo": {Type: "image", Label: "图片", Default: ""},
		"note":  {Type: "textarea", Label: "长文", Default: ""},
	}
}

func TestSaveAndReload(t *testing.T) {
	store := options.New(testutil.DB(t))
	ctx := context.Background()

	values, err := store.Save(ctx, "demo", defs(), map[string][]string{
		"accent": {"#112233"},
		"layout": {"list"},
		"count":  {"5"},
		"show":   {"1"},
		"intro":  {"你好"},
		"photo":  {"/uploads/x.png"},
		"note":   {"多行\n文字"},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if values["accent"] != "#112233" || values["count"] != 5.0 || values["show"] != true {
		t.Errorf("values = %+v", values)
	}

	values, err = store.Values(ctx, "demo", defs())
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if values["count"] != 5.0 || values["intro"] != "你好" {
		t.Errorf("reloaded = %+v", values)
	}
	if values["photo"] != "/uploads/x.png" || values["note"] != "多行\n文字" {
		t.Errorf("image/textarea = %+v", values)
	}
}

func TestRejectsInvalidValues(t *testing.T) {
	store := options.New(testutil.DB(t))
	ctx := context.Background()
	cases := []map[string][]string{
		{"accent": {"red"}},
		{"count": {"99"}},
		{"count": {"abc"}},
		{"layout": {"grid"}},
		{"photo": {"javascript:alert(1)"}},
	}
	for _, form := range cases {
		if _, err := store.Save(ctx, "demo", defs(), form); err == nil {
			t.Errorf("accepted %+v", form)
		}
	}
}

func TestInvalidStoredValueFallsBack(t *testing.T) {
	gdb := testutil.DB(t)
	store := options.New(gdb)
	ctx := context.Background()
	if err := gdb.Exec(
		"INSERT INTO theme_options (theme, key, value, updated_at) VALUES ('demo','count','oops',CURRENT_TIMESTAMP)",
	).Error; err != nil {
		t.Fatal(err)
	}
	values, err := store.Values(ctx, "demo", defs())
	if err != nil {
		t.Fatal(err)
	}
	if values["count"] != 3.0 {
		t.Errorf("fallback count = %v", values["count"])
	}
}
