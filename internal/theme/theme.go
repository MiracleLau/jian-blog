package theme

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"myblog/internal/luatheme"
	webassets "myblog/web"

	"github.com/BurntSushi/toml"
)

type Manifest struct {
	Theme struct {
		Name        string `toml:"name"`
		Slug        string `toml:"slug"`
		Version     string `toml:"version"`
		Author      string `toml:"author"`
		Description string `toml:"description"`
		Screenshot  string `toml:"screenshot"`
		Requires    string `toml:"requires"`
		Parent      string `toml:"parent"`
	} `toml:"theme"`
	Supports      map[string]bool     `toml:"supports"`
	Menus         map[string]string   `toml:"menus"`
	WidgetAreas   map[string]string   `toml:"widget_areas"`
	Options       map[string]Option   `toml:"options"`
	PageTemplates map[string]Template `toml:"page_templates"`
}

type Option struct {
	Type        string   `toml:"type"`
	Label       string   `toml:"label"`
	Description string   `toml:"description"`
	Default     any      `toml:"default"`
	Choices     []Choice `toml:"choices"`
	Min         *float64 `toml:"min"`
	Max         *float64 `toml:"max"`
	Step        *float64 `toml:"step"`
}

type Choice struct {
	Value string `toml:"value"`
	Label string `toml:"label"`
}

type Template struct {
	Name        string `toml:"name"`
	File        string `toml:"file"`
	Description string `toml:"description"`
}

type Theme struct {
	Slug        string
	Root        fs.FS
	Assets      fs.FS
	AssetHashes map[string]string
	Manifest    Manifest
	Templates   *template.Template
	// Lua is nil unless BLOG_LUA_ENABLED is on and the theme ships theme.lua.
	Lua *luatheme.Script
}

type layer struct {
	slug string
	root fs.FS
}

// LoadFS loads a theme from a filesystem whose root contains theme.toml.
// Missing templates fall back to the embedded default theme.
func LoadFS(root fs.FS, slug string) (*Theme, error) {
	return loadFS(root, slug, false)
}

// LoadFSWithLua loads a theme and evaluates theme.lua when enabled.
func LoadFSWithLua(root fs.FS, slug string, luaEnabled bool) (*Theme, error) {
	return loadFS(root, slug, luaEnabled)
}

func loadFS(root fs.FS, slug string, luaEnabled bool) (*Theme, error) {
	layers := []layer{{slug: slug, root: root}}
	if slug != "default" {
		if fallback, err := defaultLayer(); err == nil {
			layers = append(layers, fallback)
		}
	}
	return loadLayers(layers, slug, luaEnabled)
}

func defaultLayer() (layer, error) {
	root, err := fs.Sub(webassets.FS, "themes/default")
	if err != nil {
		return layer{}, err
	}
	return layer{slug: "default", root: root}, nil
}

func loadLayers(layers []layer, slug string, luaEnabled bool) (*Theme, error) {
	raw, err := fs.ReadFile(layers[0].root, "theme.toml")
	if err != nil {
		return nil, fmt.Errorf("read theme.toml: %w", err)
	}
	var manifest Manifest
	if _, err := toml.Decode(string(raw), &manifest); err != nil {
		return nil, fmt.Errorf("parse theme.toml: %w", err)
	}
	if manifest.Theme.Name == "" || manifest.Theme.Version == "" {
		return nil, fmt.Errorf("theme.toml requires theme.name and theme.version")
	}
	if manifest.Theme.Slug != "" && manifest.Theme.Slug != slug {
		return nil, fmt.Errorf("theme slug %q does not match directory %q", manifest.Theme.Slug, slug)
	}

	type source struct {
		layer layer
		name  string
	}
	var files []source
	seen := make(map[string]bool)
	var templates []string
	for _, current := range layers {
		for _, pattern := range []string{"templates/*.html", "partials/*.html", "widgets/*.html"} {
			names, err := fs.Glob(current.root, pattern)
			if err != nil {
				return nil, fmt.Errorf("list %s in theme %q: %w", pattern, current.slug, err)
			}
			for _, name := range names {
				if strings.HasPrefix(name, "templates/") {
					templates = append(templates, name)
				}
				if seen[name] {
					continue
				}
				seen[name] = true
				files = append(files, source{layer: current, name: name})
			}
		}
	}
	if len(templates) == 0 {
		return nil, fmt.Errorf("theme %q has no templates", slug)
	}
	if err := validateManifest(manifest, slug, templates); err != nil {
		return nil, fmt.Errorf("theme %q: %w", slug, err)
	}
	var script *luatheme.Script
	if luaEnabled {
		script, err = luatheme.Load(layers[0].root, "theme.lua")
		if err != nil {
			return nil, fmt.Errorf("theme %q theme.lua: %w", slug, err)
		}
	}

	assets := multiFS{}
	hashes := make(map[string]string)
	for _, current := range layers {
		sub, err := fs.Sub(current.root, "assets")
		if err != nil {
			return nil, fmt.Errorf("theme assets: %w", err)
		}
		assets.layers = append(assets.layers, sub)
		if err := fs.WalkDir(sub, ".", func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, fs.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if _, exists := hashes[name]; exists {
				return nil
			}
			body, err := fs.ReadFile(sub, name)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(body)
			hashes[name] = hex.EncodeToString(sum[:8])
			return nil
		}); err != nil {
			return nil, fmt.Errorf("hash theme assets: %w", err)
		}
	}

	funcs := template.FuncMap{
		"asset": func(name string) string {
			name = strings.TrimPrefix(name, "/")
			parts := strings.Split(name, "/")
			for i := range parts {
				parts[i] = url.PathEscape(parts[i])
			}
			version := hashes[name]
			if version == "" {
				version = manifest.Theme.Version
			}
			return "/theme-assets/" + url.PathEscape(slug) + "/" + strings.Join(parts, "/") +
				"?v=" + url.QueryEscape(version)
		},
		"formatDate": func(t time.Time, layout string) string {
			if t.IsZero() {
				return ""
			}
			return t.Format(layout)
		},
		"year": func() int { return time.Now().Year() },
		// Overridden per request by RenderFuncs with the saved values.
		"themeOption": func(string) any { return nil },
	}
	for name, fn := range script.Funcs() {
		funcs[name] = fn
	}

	tmpl := template.New(slug).Funcs(funcs)
	for _, file := range files {
		body, err := fs.ReadFile(file.layer.root, file.name)
		if err != nil {
			return nil, fmt.Errorf("read template %s: %w", file.name, err)
		}
		// Name templates by their path so partials and the template
		// hierarchy keep stable names across themes.
		if _, err := tmpl.New(file.name).Parse(string(body)); err != nil {
			return nil, fmt.Errorf("parse template %s from theme %q: %w", file.name, file.layer.slug, err)
		}
	}

	return &Theme{
		Slug: slug, Root: layers[0].root, Assets: assets, AssetHashes: hashes,
		Manifest: manifest, Templates: tmpl, Lua: script,
	}, nil
}

// multiFS opens a path from the first layer that has it, so child theme
// assets win over parent and default assets.
type multiFS struct {
	layers []fs.FS
}

func (m multiFS) Open(name string) (fs.File, error) {
	for _, current := range m.layers {
		file, err := current.Open(name)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return nil, fs.ErrNotExist
}

func (t *Theme) Render(name string, data any) ([]byte, error) {
	return t.RenderFuncs(name, data, nil)
}

// RenderWidget renders a theme's widgets/<type>.html override when present.
func (t *Theme) RenderWidget(widgetType string, data any) (string, error) {
	name := "widgets/" + widgetType + ".html"
	if t.Templates.Lookup(name) == nil {
		return "", nil
	}
	clone, err := t.Templates.Clone()
	if err != nil {
		return "", fmt.Errorf("clone widget templates: %w", err)
	}
	var buf bytes.Buffer
	if err := clone.ExecuteTemplate(&buf, name, data); err != nil {
		return "", fmt.Errorf("render widget %s: %w", widgetType, err)
	}
	return buf.String(), nil
}

// RenderFuncs renders with request-scoped template functions such as
// themeOption. The clone keeps the cached template set untouched.
func (t *Theme) RenderFuncs(name string, data any, funcs template.FuncMap) ([]byte, error) {
	clone, err := t.Templates.Clone()
	if err != nil {
		return nil, fmt.Errorf("clone templates: %w", err)
	}
	if funcs != nil {
		clone.Funcs(funcs)
	}
	var buf bytes.Buffer
	if err := clone.ExecuteTemplate(&buf, "templates/"+name+".html", data); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

func (t *Theme) HasTemplate(name string) bool {
	return t.Templates.Lookup("templates/"+name+".html") != nil
}

type Manager struct {
	mu         sync.RWMutex
	themesDir  string
	logger     *slog.Logger
	current    *Theme
	luaEnabled bool
	installMu  sync.Mutex
}

// ManagerOption configures the theme manager.
type ManagerOption func(*Manager)

// WithLua enables theme.lua evaluation. It is off by default.
func WithLua(enabled bool) ManagerOption {
	return func(m *Manager) { m.luaEnabled = enabled }
}

func NewManager(themesDir string, logger *slog.Logger, opts ...ManagerOption) (*Manager, error) {
	if logger == nil {
		logger = slog.Default()
	}
	m := &Manager{themesDir: themesDir, logger: logger}
	for _, opt := range opts {
		opt(m)
	}
	th, err := m.load("default")
	if err != nil {
		logger.Warn("disk default theme failed, using embedded theme", "error", err)
		th, err = loadEmbedded()
		if err != nil {
			return nil, err
		}
	}
	m.current = th
	return m, nil
}

func (m *Manager) Current() *Theme {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current
}

// Load validates and layers a theme without activating it.
func (m *Manager) Load(slug string) (*Theme, error) {
	return m.load(slug)
}

type Info struct {
	Slug        string
	Name        string
	Version     string
	Author      string
	Description string
	Screenshot  string
	Parent      string
	Active      bool
	Error       string
	HasLua      bool
	Backup      bool
}

// List scans the themes directory and reports load errors without hiding
// the other themes.
func (m *Manager) List() []Info {
	current := m.Current()
	entries, err := os.ReadDir(m.themesDir)
	if err != nil {
		entries = nil
	}
	infos := make([]Info, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		slug := entry.Name()
		seen[slug] = true
		info := Info{Slug: slug, Active: current != nil && current.Slug == slug}
		th, loadErr := m.load(slug)
		if loadErr != nil {
			info.Error = loadErr.Error()
			if manifest, err := readManifest(os.DirFS(filepath.Join(m.themesDir, slug))); err == nil {
				info.Name = manifest.Theme.Name
				info.Version = manifest.Theme.Version
				info.Parent = manifest.Theme.Parent
			}
			infos = append(infos, info)
			continue
		}
		info.Name = th.Manifest.Theme.Name
		info.Version = th.Manifest.Theme.Version
		info.Author = th.Manifest.Theme.Author
		info.Description = th.Manifest.Theme.Description
		info.Screenshot = strings.TrimPrefix(th.Manifest.Theme.Screenshot, "assets/")
		info.Parent = th.Manifest.Theme.Parent
		info.HasLua = hasLua(th.Root)
		info.Backup = m.BackupAvailable(slug)
		infos = append(infos, info)
	}
	// Bundled themes stay available even without a copy under themes/.
	if bundled, err := fs.ReadDir(webassets.FS, "themes"); err == nil {
		for _, entry := range bundled {
			slug := entry.Name()
			if !entry.IsDir() || seen[slug] {
				continue
			}
			seen[slug] = true
			info := Info{Slug: slug, Active: current != nil && current.Slug == slug}
			th, loadErr := m.load(slug)
			if loadErr != nil {
				info.Error = loadErr.Error()
				infos = append(infos, info)
				continue
			}
			info.Name = th.Manifest.Theme.Name
			info.Version = th.Manifest.Theme.Version
			info.Author = th.Manifest.Theme.Author
			info.Description = th.Manifest.Theme.Description
			info.Screenshot = strings.TrimPrefix(th.Manifest.Theme.Screenshot, "assets/")
			info.Parent = th.Manifest.Theme.Parent
			info.HasLua = hasLua(th.Root)
			info.Backup = m.BackupAvailable(slug)
			infos = append(infos, info)
		}
	}
	return infos
}

// Activate loads a theme and makes it current only when it is valid.
func (m *Manager) Activate(slug string) error {
	th, err := m.load(slug)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.current = th
	m.mu.Unlock()
	return nil
}

func (m *Manager) Reload() error {
	current := m.Current()
	if current == nil {
		return fmt.Errorf("no active theme")
	}
	th, err := m.load(current.Slug)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.current = th
	m.mu.Unlock()
	return nil
}

func (m *Manager) load(slug string) (*Theme, error) {
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("invalid theme slug %q", slug)
	}
	seen := make(map[string]bool)
	var layers []layer
	current := slug
	for {
		if seen[current] {
			return nil, fmt.Errorf("theme parent cycle at %q", current)
		}
		seen[current] = true
		root, err := m.themeRoot(current)
		if err != nil {
			if current == slug {
				return nil, err
			}
			return nil, fmt.Errorf("parent theme %q: %w", current, err)
		}
		manifest, err := readManifest(root)
		if err != nil {
			return nil, fmt.Errorf("theme %q: %w", current, err)
		}
		layers = append(layers, layer{slug: current, root: root})
		parent := manifest.Theme.Parent
		if parent == "" {
			break
		}
		current = parent
	}
	if !seen["default"] {
		fallback, err := defaultLayer()
		if err != nil {
			return nil, err
		}
		layers = append(layers, fallback)
	}
	return loadLayers(layers, slug, m.luaEnabled)
}

func (m *Manager) themeRoot(slug string) (fs.FS, error) {
	dir := filepath.Join(m.themesDir, slug)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return os.DirFS(dir), nil
	}
	root, err := fs.Sub(webassets.FS, "themes/"+slug)
	if err == nil {
		if _, statErr := fs.Stat(root, "theme.toml"); statErr == nil {
			return root, nil
		}
	}
	return nil, fmt.Errorf("theme %q not found in %s", slug, m.themesDir)
}

func readManifest(root fs.FS) (Manifest, error) {
	raw, err := fs.ReadFile(root, "theme.toml")
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if _, err := toml.Decode(string(raw), &manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func loadEmbedded() (*Theme, error) {
	root, err := fs.Sub(webassets.FS, "themes/default")
	if err != nil {
		return nil, fmt.Errorf("embedded default theme: %w", err)
	}
	return LoadFS(root, "default")
}

func hasLua(root fs.FS) bool {
	_, err := fs.Stat(root, "theme.lua")
	return err == nil
}
