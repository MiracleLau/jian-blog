package luatheme_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"myblog/internal/luatheme"
)

func call(script *luatheme.Script, name string, args ...any) (any, error) {
	fn, ok := script.Funcs()[name].(func(...any) (any, error))
	if !ok {
		return nil, fmt.Errorf("%s is not registered", name)
	}
	return fn(args...)
}

func load(t *testing.T, source string) *luatheme.Script {
	t.Helper()
	script, err := luatheme.Load(fstest.MapFS{
		"theme.lua": &fstest.MapFile{Data: []byte(source)},
	}, "theme.lua")
	if err != nil {
		t.Fatalf("load theme.lua: %v", err)
	}
	return script
}

func TestSandboxRemovesDangerousGlobals(t *testing.T) {
	script := load(t, `
filter("probe", function()
  for _, name in ipairs({"os", "io", "package", "require", "dofile", "loadfile", "load", "loadstring", "print", "debug"}) do
    if _G[name] ~= nil then error(name .. " is reachable") end
  end
  return "ok"
end)
`)
	value, err := call(script, "lua_probe")
	if err != nil {
		t.Fatalf("probe filter: %v", err)
	}
	if value != "ok" {
		t.Errorf("probe = %v", value)
	}
}

func TestFilterRunsInSandbox(t *testing.T) {
	script := load(t, `
filter("shout", function(value)
  return string.upper(tostring(value)) .. "!"
end)
`)
	value, err := call(script, "lua_shout", "hello")
	if err != nil {
		t.Fatalf("filter: %v", err)
	}
	if value != "HELLO!" {
		t.Errorf("filter = %v", value)
	}
}

func TestShortcodesAndActions(t *testing.T) {
	script := load(t, `
page_path = ""
action("init", function(env) page_path = env.path end)
shortcode("badge", function(text, attrs)
  return '<span class="badge ' .. attrs.tone .. '">' .. text .. '</span>'
end)
shortcode("path", function() return page_path end)
`)
	out, err := script.Expand(context.Background(),
		`<p>[badge tone="hot"]新[/badge]</p><pre>[badge tone="x"]代码[/badge]</pre><p>[path/]</p>`,
		map[string]string{"path": "/hello"})
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if !strings.Contains(out, `<span class="badge hot">新</span>`) {
		t.Errorf("paired shortcode missing: %s", out)
	}
	if !strings.Contains(out, `<pre>[badge tone="x"]代码[/badge]</pre>`) {
		t.Errorf("pre block was modified: %s", out)
	}
	if !strings.Contains(out, "<p>/hello</p>") {
		t.Errorf("action env not visible to shortcode: %s", out)
	}
}

func TestInfiniteLoopIsStopped(t *testing.T) {
	start := time.Now()
	if _, err := luatheme.Load(fstest.MapFS{
		"theme.lua": &fstest.MapFile{Data: []byte(`while true do end`)},
	}, "theme.lua"); err == nil {
		t.Fatal("infinite loop at load was accepted")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("load took %s, timeout not enforced", elapsed)
	}

	script := load(t, `filter("spin", function() while true do end end)`)
	start = time.Now()
	if _, err := call(script, "lua_spin"); err == nil {
		t.Fatal("infinite filter was accepted")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("filter took %s, timeout not enforced", elapsed)
	}
}

func TestSourceSizeLimit(t *testing.T) {
	big := strings.Repeat("-- pad\n", luatheme.MaxSourceSize/7+10)
	if _, err := luatheme.Load(fstest.MapFS{
		"theme.lua": &fstest.MapFile{Data: []byte(big)},
	}, "theme.lua"); err == nil {
		t.Fatal("oversized theme.lua accepted")
	}
}

func TestShortcodeErrorsSurface(t *testing.T) {
	script := load(t, `shortcode("boom", function() error("nope") end)`)
	if _, err := script.Expand(context.Background(), "[boom/]", nil); err == nil {
		t.Fatal("shortcode error was swallowed")
	}
}

func TestMissingScriptIsNil(t *testing.T) {
	script, err := luatheme.Load(fstest.MapFS{}, "theme.lua")
	if err != nil || script != nil {
		t.Fatalf("missing script = %v, %v", script, err)
	}
}
