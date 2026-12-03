package theme_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"myblog/internal/theme"
)

const luaTheme = `[theme]
name = "Lua Demo"
slug = "demo"
version = "1.0.0"
`

func TestThemeLuaFilter(t *testing.T) {
	files := fstest.MapFS{
		"theme.toml":          &fstest.MapFile{Data: []byte(luaTheme)},
		"theme.lua":           &fstest.MapFile{Data: []byte(`filter("shout", function(value) return string.upper(value) .. "!" end)`)},
		"templates/home.html": &fstest.MapFile{Data: []byte(`{{ lua_shout "hi" }}`)},
	}
	th, err := theme.LoadFSWithLua(files, "demo", true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	body, err := th.Render("home", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.TrimSpace(string(body)) != "HI!" {
		t.Errorf("render = %q", body)
	}
}

func TestThemeLuaDisabledByDefault(t *testing.T) {
	files := fstest.MapFS{
		"theme.toml":          &fstest.MapFile{Data: []byte(luaTheme)},
		"theme.lua":           &fstest.MapFile{Data: []byte(`while true do end`)},
		"templates/home.html": &fstest.MapFile{Data: []byte(`plain`)},
	}
	th, err := theme.LoadFS(files, "demo")
	if err != nil {
		t.Fatalf("disabled Lua still evaluated: %v", err)
	}
	if th.Lua != nil {
		t.Error("Lua script loaded while disabled")
	}
}

func TestThemeLuaSyntaxErrorFailsLoad(t *testing.T) {
	files := fstest.MapFS{
		"theme.toml":          &fstest.MapFile{Data: []byte(luaTheme)},
		"theme.lua":           &fstest.MapFile{Data: []byte(`filter("x", function(`)},
		"templates/home.html": &fstest.MapFile{Data: []byte(`x`)},
	}
	if _, err := theme.LoadFSWithLua(files, "demo", true); err == nil {
		t.Fatal("broken theme.lua accepted")
	}
}
