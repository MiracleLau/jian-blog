package theme_test

import (
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"myblog/internal/theme"
	webassets "myblog/web"
)

func TestEmbeddedDefaultThemeRenders(t *testing.T) {
	root, err := fs.Sub(webassets.FS, "themes/default")
	if err != nil {
		t.Fatalf("embedded theme: %v", err)
	}
	th, err := theme.LoadFS(root, "default")
	if err != nil {
		t.Fatalf("load theme: %v", err)
	}
	if !th.HasTemplate("home") {
		t.Fatal("home template missing")
	}
	body, err := th.Render("home", map[string]any{
		"SiteTitle": "测试站点",
		"Year":      2026,
	})
	if err != nil {
		t.Fatalf("render home: %v", err)
	}
	if !strings.Contains(string(body), "测试站点") {
		t.Error("rendered home missing site title")
	}
	if !strings.Contains(string(body), "/theme-assets/default/css/style.css") {
		t.Error("rendered home missing theme asset URL")
	}
}

func TestMalformedManifestFails(t *testing.T) {
	bad := fstest.MapFS{
		"theme.toml":       &fstest.MapFile{Data: []byte("not valid = [")},
		"templates/a.html": &fstest.MapFile{Data: []byte("{{define \"x\"}}x{{end}}")},
	}
	if _, err := theme.LoadFS(bad, "bad"); err == nil {
		t.Fatal("malformed manifest accepted")
	}
}

func TestTemplateParseFailureIsReported(t *testing.T) {
	bad := fstest.MapFS{
		"theme.toml": &fstest.MapFile{Data: []byte(`
[theme]
name = "Bad"
version = "1.0.0"
`)},
		"templates/home.html": &fstest.MapFile{Data: []byte(`{{if}}`)},
	}
	if _, err := theme.LoadFS(bad, "bad"); err == nil {
		t.Fatal("broken template accepted")
	}
}

func loadTheme(t *testing.T, manifest string) (*theme.Theme, error) {
	t.Helper()
	files := fstest.MapFS{
		"theme.toml":                &fstest.MapFile{Data: []byte(manifest)},
		"templates/home.html":       &fstest.MapFile{Data: []byte("home")},
		"templates/page-about.html": &fstest.MapFile{Data: []byte("about")},
	}
	return theme.LoadFS(files, "demo")
}

func TestManifestValidation(t *testing.T) {
	valid := `
[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
parent = "base"

[menus]
primary = "主导航"

[widget_areas]
sidebar = "侧边栏"

[options.accent]
type = "color"
label = "强调色"
default = "#416B5B"

[options.layout]
type = "select"
label = "布局"
default = "list"
choices = [{ value = "list", label = "列表" }, { value = "grid", label = "网格" }]

[options.count]
type = "number"
label = "数量"
default = 3
min = 1
max = 9

[page_templates.about]
name = "关于页"
file = "page-about.html"
`
	if _, err := loadTheme(t, valid); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	cases := map[string]string{
		"bad version": `
[theme]
name = "Demo"
version = "one"
`,
		"unknown option": `
[theme]
name = "Demo"
version = "1.0.0"
[options.x]
type = "magic"
label = "X"
`,
		"select without choices": `
[theme]
name = "Demo"
version = "1.0.0"
[options.x]
type = "select"
label = "X"
`,
		"default outside choices": `
[theme]
name = "Demo"
version = "1.0.0"
[options.x]
type = "select"
label = "X"
default = "c"
choices = [{ value = "a", label = "A" }]
`,
		"missing page template file": `
[theme]
name = "Demo"
version = "1.0.0"
[page_templates.x]
name = "X"
file = "page-missing.html"
`,
		"empty menu label": `
[theme]
name = "Demo"
version = "1.0.0"
[menus]
primary = ""
`,
		"min above max": `
[theme]
name = "Demo"
version = "1.0.0"
[options.n]
type = "number"
label = "N"
min = 9
max = 1
`,
	}
	for name, manifest := range cases {
		if _, err := loadTheme(t, manifest); err == nil {
			t.Errorf("%s: manifest accepted", name)
		}
	}
}

func writeTheme(t *testing.T, dir, slug, parent string, templates, partials, assets map[string]string) {
	t.Helper()
	root := filepath.Join(dir, slug)
	manifest := "[theme]\nname = \"" + slug + "\"\nslug = \"" + slug + "\"\nversion = \"1.0.0\"\n"
	if parent != "" {
		manifest += "parent = \"" + parent + "\"\n"
	}
	files := map[string]string{"theme.toml": manifest}
	for name, body := range templates {
		files["templates/"+name] = body
	}
	for name, body := range partials {
		files["partials/"+name] = body
	}
	for name, body := range assets {
		files["assets/"+name] = body
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChildThemeLayersParentAndDefault(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "base", "", map[string]string{
		"home.html":   `<html>{{template "partials/header.html" .}}home-body</html>`,
		"single.html": `single-body`,
	}, map[string]string{"header.html": "base-header"}, map[string]string{"css/base.css": "base"})
	writeTheme(t, dir, "kid", "base", nil,
		map[string]string{"header.html": "kid-header"},
		map[string]string{"css/app.css": "kid"})

	manager, err := theme.NewManager(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	th, err := manager.Load("kid")
	if err != nil {
		t.Fatalf("load child: %v", err)
	}
	body, err := th.Render("home", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(string(body), "kid-header") || !strings.Contains(string(body), "home-body") {
		t.Errorf("child/parent merge = %s", body)
	}
	if !th.HasTemplate("single") {
		t.Error("parent template missing")
	}
	if !th.HasTemplate("archive") {
		t.Error("default fallback template missing")
	}
	for name, want := range map[string]string{
		"css/app.css":  "kid",
		"css/base.css": "base",
	} {
		file, err := th.Assets.Open(name)
		if err != nil {
			t.Errorf("asset %s: %v", name, err)
			continue
		}
		data, _ := io.ReadAll(file)
		_ = file.Close()
		if string(data) != want {
			t.Errorf("asset %s = %q, want %q", name, data, want)
		}
	}
}

func TestMissingParentAndCycleRejected(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "orphan", "missing", map[string]string{"home.html": "x"}, nil, nil)
	writeTheme(t, dir, "a", "b", map[string]string{"home.html": "a"}, nil, nil)
	writeTheme(t, dir, "b", "a", map[string]string{"home.html": "b"}, nil, nil)

	manager, err := theme.NewManager(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	if _, err := manager.Load("orphan"); err == nil {
		t.Error("missing parent accepted")
	}
	if _, err := manager.Load("a"); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("cycle error = %v", err)
	}
}
