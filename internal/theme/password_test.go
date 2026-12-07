package theme_test

import (
	"io/fs"
	"strings"
	"testing"

	"myblog/internal/theme"
	webassets "myblog/web"
)

func TestEmbeddedThemesHavePasswordPage(t *testing.T) {
	for _, slug := range []string{"default", "aurora", "pixel", "wap"} {
		t.Run(slug, func(t *testing.T) {
			root, err := fs.Sub(webassets.FS, "themes/"+slug)
			if err != nil {
				t.Fatalf("embedded theme: %v", err)
			}
			th, err := theme.LoadFS(root, slug)
			if err != nil {
				t.Fatalf("load theme: %v", err)
			}
			if !th.HasTemplate("password") {
				t.Fatal("password template missing")
			}
			body, err := th.Render("password", map[string]any{
				"SiteTitle":    "测试站点",
				"SiteSubtitle": "站点副标题",
				"Post":         map[string]any{"Title": "密码文章"},
				"ContentID":    7,
				"CSRF":         "token",
			})
			if err != nil {
				t.Fatalf("render password: %v", err)
			}
			for _, want := range []string{"密码文章", `/unlock/7`, `name="csrf_token"`} {
				if !strings.Contains(string(body), want) {
					t.Errorf("password page missing %q", want)
				}
			}
		})
	}
}
