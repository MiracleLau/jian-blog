// Package luatheme runs a theme's theme.lua in a small sandbox. The sandbox
// only opens the base, table, string and math libraries; os, io, package,
// require, dofile, loadfile, load and debug are unavailable. Every call is
// bounded by a context deadline and a call-stack limit.
package luatheme

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"regexp"
	"strings"
	"time"

	glua "github.com/yuin/gopher-lua"
)

const (
	// MaxSourceSize keeps theme.lua small enough to run on every request.
	MaxSourceSize = 64 << 10
	// Timeout bounds any single script run, including a filter call.
	Timeout = 200 * time.Millisecond
)

var (
	errTooLarge = fmt.Errorf("theme.lua exceeds %d bytes", MaxSourceSize)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	pairedRe    = regexp.MustCompile(`(?s)\[([a-z][a-z0-9_-]*)((?:\s+[^\[\]]*)?)\](.*?)\[/\s*([a-z][a-z0-9_-]*)\s*\]`)
	selfRe      = regexp.MustCompile(`\[([a-z][a-z0-9_-]*)((?:\s+[^\[\]]*)?)/\]`)
	attrRe      = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	protectedRe = regexp.MustCompile(`(?is)<pre\b[^>]*>.*?</pre>|<code\b[^>]*>.*?</code>|<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>`)
)

// Script is a validated theme.lua source. It is safe for concurrent use: each
// call creates its own Lua state.
type Script struct {
	source  string
	filters map[string]bool
}

type registry struct {
	filters    map[string]*glua.LFunction
	shortcodes map[string]*glua.LFunction
	actions    map[string]*glua.LFunction
}

// Load reads and validates theme.lua. A nil script means the theme has no Lua.
func Load(fsys fs.FS, name string) (*Script, error) {
	raw, err := fs.ReadFile(fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(raw) > MaxSourceSize {
		return nil, errTooLarge
	}
	script := &Script{source: string(raw), filters: map[string]bool{}}
	L, reg, stop, err := script.newState(context.Background())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	stop()
	L.Close()
	for name := range reg.filters {
		script.filters[name] = true
	}
	return script, nil
}

// Filters returns the registered filter names.
func (s *Script) Filters() []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.filters))
	for name := range s.filters {
		names = append(names, name)
	}
	return names
}

// Funcs exposes filters to html/template as lua_<name>. The prefix keeps theme
// functions from shadowing asset, themeOption or built-in template functions.
func (s *Script) Funcs() template.FuncMap {
	if s == nil {
		return nil
	}
	funcs := template.FuncMap{}
	for name := range s.filters {
		filter := name
		funcs["lua_"+filter] = func(args ...any) (any, error) {
			return s.callFilter(context.Background(), filter, args...)
		}
	}
	return funcs
}

func (s *Script) callFilter(ctx context.Context, name string, args ...any) (any, error) {
	L, reg, stop, err := s.newState(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()
	defer L.Close()
	fn := reg.filters[name]
	if fn == nil {
		return nil, fmt.Errorf("filter %q is not registered", name)
	}
	values := make([]glua.LValue, 0, len(args))
	for _, arg := range args {
		values = append(values, toLValue(L, arg))
	}
	if err := L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}, values...); err != nil {
		return nil, fmt.Errorf("filter %s: %w", name, err)
	}
	result := L.Get(-1)
	L.Pop(1)
	return fromLValue(result)
}

func (s *Script) newState(ctx context.Context) (*glua.LState, *registry, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	L := glua.NewState(glua.Options{SkipOpenLibs: true, CallStackSize: 128})
	glua.OpenBase(L)
	glua.OpenTable(L)
	glua.OpenString(L)
	glua.OpenMath(L)
	for _, name := range []string{
		"dofile", "loadfile", "load", "loadstring", "require", "module",
		"print", "collectgarbage", "newproxy", "debug", "os", "io", "package",
	} {
		L.SetGlobal(name, glua.LNil)
	}
	L.SetContext(ctx)
	reg := &registry{
		filters:    map[string]*glua.LFunction{},
		shortcodes: map[string]*glua.LFunction{},
		actions:    map[string]*glua.LFunction{},
	}
	L.SetGlobal("filter", L.NewFunction(register(reg.filters)))
	L.SetGlobal("shortcode", L.NewFunction(register(reg.shortcodes)))
	L.SetGlobal("action", L.NewFunction(register(reg.actions)))
	if err := L.DoString(s.source); err != nil {
		L.Close()
		cancel()
		return nil, nil, nil, err
	}
	return L, reg, cancel, nil
}

func register(target map[string]*glua.LFunction) glua.LGFunction {
	return func(L *glua.LState) int {
		name := L.CheckString(1)
		fn := L.CheckFunction(2)
		if !namePattern.MatchString(name) {
			L.RaiseError("name %q must use lowercase letters, digits and _", name)
			return 0
		}
		target[name] = fn
		return 0
	}
}

// Expand runs actions and replaces registered shortcodes in rendered HTML.
// Shortcodes inside pre/code/script/style are left alone.
func (s *Script) Expand(ctx context.Context, body string, env map[string]string) (string, error) {
	if s == nil {
		return body, nil
	}
	L, reg, stop, err := s.newState(ctx)
	if err != nil {
		return "", err
	}
	defer stop()
	defer L.Close()
	if len(reg.actions) > 0 {
		table := envTable(L, env)
		for name, fn := range reg.actions {
			if err := L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}, table); err != nil {
				return "", fmt.Errorf("action %s: %w", name, err)
			}
			L.Pop(1)
		}
	}
	if len(reg.shortcodes) == 0 {
		return body, nil
	}
	var out strings.Builder
	last := 0
	for _, loc := range protectedRe.FindAllStringIndex(body, -1) {
		expanded, err := expandShortcodes(body[last:loc[0]], L, reg.shortcodes)
		if err != nil {
			return "", err
		}
		out.WriteString(expanded)
		out.WriteString(body[loc[0]:loc[1]])
		last = loc[1]
	}
	expanded, err := expandShortcodes(body[last:], L, reg.shortcodes)
	if err != nil {
		return "", err
	}
	out.WriteString(expanded)
	return out.String(), nil
}

func expandShortcodes(segment string, L *glua.LState, shortcodes map[string]*glua.LFunction) (string, error) {
	var firstErr error
	replace := func(source string) string {
		var out strings.Builder
		last := 0
		for _, m := range pairedRe.FindAllStringSubmatchIndex(source, -1) {
			name := source[m[2]:m[3]]
			closing := source[m[8]:m[9]]
			fn := shortcodes[name]
			if fn == nil || name != closing {
				continue
			}
			text := unescapeMarker(source[m[6]:m[7]])
			attrs := parseAttrs(unescapeMarker(source[m[4]:m[5]]))
			rendered, err := callShortcode(L, fn, text, attrs)
			if err != nil {
				firstErr = err
				return source
			}
			out.WriteString(source[last:m[0]])
			out.WriteString(rendered)
			last = m[1]
		}
		if last == 0 {
			return source
		}
		out.WriteString(source[last:])
		return out.String()
	}
	expanded := replace(segment)
	if firstErr != nil {
		return "", firstErr
	}
	// Self-closing shortcodes are expanded after paired ones.
	expanded = selfRe.ReplaceAllStringFunc(expanded, func(match string) string {
		if firstErr != nil {
			return match
		}
		groups := selfRe.FindStringSubmatch(match)
		fn := shortcodes[groups[1]]
		if fn == nil {
			return match
		}
		rendered, err := callShortcode(L, fn, "", parseAttrs(unescapeMarker(groups[2])))
		if err != nil {
			firstErr = err
			return match
		}
		return rendered
	})
	if firstErr != nil {
		return "", firstErr
	}
	return expanded, nil
}

func callShortcode(L *glua.LState, fn *glua.LFunction, text string, attrs map[string]string) (string, error) {
	if err := L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}, glua.LString(text), envTable(L, attrs)); err != nil {
		return "", fmt.Errorf("shortcode: %w", err)
	}
	result := L.Get(-1)
	L.Pop(1)
	switch value := result.(type) {
	case *glua.LNilType:
		return "", nil
	case glua.LString:
		return string(value), nil
	case glua.LNumber:
		return value.String(), nil
	case glua.LBool:
		return value.String(), nil
	default:
		return "", fmt.Errorf("shortcode returned %s, want string", result.Type())
	}
}

// unescapeMarker reverses the HTML escaping goldmark applies to the text of a
// shortcode marker, so attributes written as tone="tip" still parse.
func unescapeMarker(raw string) string {
	replacer := strings.NewReplacer(
		"&#34;", `"`, "&quot;", `"`, "&#39;", "'", "&#x27;", "'",
		"&lt;", "<", "&gt;", ">", "&amp;", "&",
	)
	return replacer.Replace(raw)
}

func parseAttrs(raw string) map[string]string {
	attrs := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(raw, -1) {
		value := m[2]
		if m[3] != "" {
			value = m[3]
		}
		attrs[m[1]] = value
	}
	return attrs
}

func envTable(L *glua.LState, values map[string]string) *glua.LTable {
	table := L.NewTable()
	for key, value := range values {
		L.SetField(table, key, glua.LString(value))
	}
	return table
}

func toLValue(L *glua.LState, value any) glua.LValue {
	switch v := value.(type) {
	case nil:
		return glua.LNil
	case string:
		return glua.LString(v)
	case bool:
		return glua.LBool(v)
	case int:
		return glua.LNumber(v)
	case int64:
		return glua.LNumber(v)
	case float64:
		return glua.LNumber(v)
	case float32:
		return glua.LNumber(v)
	default:
		return glua.LString(fmt.Sprint(v))
	}
}

func fromLValue(value glua.LValue) (any, error) {
	switch v := value.(type) {
	case *glua.LNilType:
		return "", nil
	case glua.LString:
		return string(v), nil
	case glua.LNumber:
		return float64(v), nil
	case glua.LBool:
		return bool(v), nil
	default:
		return nil, fmt.Errorf("filter returned %s, want string or number", value.Type())
	}
}
