package theme_test

import (
	"io/fs"
	"strings"
	"testing"

	"myblog/internal/theme"
	webassets "myblog/web"
)

func TestEmbeddedWAPThemeRenders(t *testing.T) {
	root, err := fs.Sub(webassets.FS, "themes/wap")
	if err != nil {
		t.Fatalf("embedded theme: %v", err)
	}
	th, err := theme.LoadFS(root, "wap")
	if err != nil {
		t.Fatalf("load theme: %v", err)
	}
	body, err := th.Render("home", map[string]any{
		"SiteTitle":  "像素之间",
		"Year":       2026,
		"Page":       1,
		"TotalPages": 1,
		"Posts": []map[string]any{{
			"Title":   "第一篇笔记",
			"Path":    "/first",
			"Summary": "摘要",
			"Date":    "2026-12-04",
			"Kind":    "post",
		}},
	})
	if err != nil {
		t.Fatalf("render home: %v", err)
	}
	for _, want := range []string{"像素之间", "第一篇笔记", "2026-12-04", "/theme-assets/wap/css/wap.css", "WAP INSPIRED"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("rendered home missing %q", want)
		}
	}
}
