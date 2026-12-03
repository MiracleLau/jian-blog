package web_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"myblog/internal/auth"
	"myblog/internal/config"
	"myblog/internal/content"
	"myblog/internal/media"
	"myblog/internal/menu"
	"myblog/internal/options"
	"myblog/internal/settings"
	"myblog/internal/testutil"
	"myblog/internal/theme"
	"myblog/internal/web"
	"myblog/internal/widget"

	"gorm.io/gorm"
)

type testEnv struct {
	ts        *httptest.Server
	client    *http.Client
	jar       http.CookieJar
	db        *gorm.DB
	themesDir string
}

func newEnv(t *testing.T, maxLogins int) *testEnv {
	t.Helper()
	return newEnvWith(t, maxLogins, false)
}

func newEnvWithLua(t *testing.T, maxLogins int) *testEnv {
	t.Helper()
	return newEnvWith(t, maxLogins, true)
}

func newEnvWith(t *testing.T, maxLogins int, luaEnabled bool) *testEnv {
	t.Helper()
	gdb := testutil.DB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	themesDir := t.TempDir()
	themes, err := theme.NewManager(themesDir, logger, theme.WithLua(luaEnabled))
	if err != nil {
		t.Fatalf("theme manager: %v", err)
	}
	cfg := config.Config{
		Addr:       "127.0.0.1:0",
		DataDir:    t.TempDir(),
		ThemesDir:  themesDir,
		BaseURL:    "http://example.test",
		Env:        "test",
		Secret:     "test-secret",
		SessionTTL: time.Hour,
		LogLevel:   slog.LevelError,
		LuaEnabled: luaEnabled,
	}
	srv, err := web.New(web.Deps{
		Config:   cfg,
		DB:       gdb,
		Logger:   logger,
		Sessions: auth.NewManager(gdb, cfg.SessionTTL, false),
		Limiter:  auth.NewLimiter(maxLogins, 15*time.Minute),
		Themes:   themes,
		Settings: settings.New(gdb),
		Content:  content.New(gdb),
		Media:    media.New(gdb, filepath.Join(cfg.DataDir, "uploads")),
		Menus:    menu.New(gdb),
		Options:  options.New(gdb),
		Widgets:  widget.New(gdb),
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	return &testEnv{
		ts: ts,
		client: &http.Client{
			Jar: jar,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		jar:       jar,
		db:        gdb,
		themesDir: cfg.ThemesDir,
	}
}

func (e *testEnv) request(t *testing.T, method, path string, form url.Values) *http.Response {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, e.ts.URL+path, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func (e *testEnv) csrf(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(e.ts.URL)
	if err != nil {
		t.Fatalf("parse test URL: %v", err)
	}
	for _, c := range e.jar.Cookies(u) {
		if c.Name == "blog_csrf" {
			return c.Value
		}
	}
	t.Fatal("csrf cookie not set")
	return ""
}

func (e *testEnv) form(t *testing.T, values map[string]string) url.Values {
	t.Helper()
	form := url.Values{}
	for k, v := range values {
		form.Set(k, v)
	}
	form.Set("csrf_token", e.csrf(t))
	return form
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

func (e *testEnv) setupAdmin(t *testing.T, username, password string) {
	t.Helper()
	resp := e.request(t, http.MethodGet, "/admin/setup", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET setup = %d, want 200", resp.StatusCode)
	}
	resp = e.request(t, http.MethodPost, "/admin/setup", e.form(t, map[string]string{
		"username":         username,
		"password":         password,
		"password_confirm": password,
		"site_title":       "测试博客",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST setup = %d, want 303", resp.StatusCode)
	}
}

func TestPublicPages(t *testing.T) {
	e := newEnv(t, 5)

	resp := e.request(t, http.MethodGet, "/", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "还没有文章") {
		t.Error("home page missing placeholder content")
	}

	resp = e.request(t, http.MethodGet, "/healthz", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Errorf("healthz = %d %q", resp.StatusCode, body)
	}

	resp = e.request(t, http.MethodGet, "/missing-page", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "这一页不在这里") {
		t.Errorf("404 = %d %q", resp.StatusCode, body)
	}

	resp = e.request(t, http.MethodGet, "/theme-assets/default/css/style.css", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "--paper") {
		t.Errorf("theme asset = %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "public") {
		t.Errorf("theme asset cache-control = %q", cc)
	}

	resp = e.request(t, http.MethodGet, "/theme-assets/other/css/style.css", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("foreign theme asset = %d, want 404", resp.StatusCode)
	}
}

func TestSetupFlowAndCSRF(t *testing.T) {
	e := newEnv(t, 5)

	resp := e.request(t, http.MethodGet, "/admin/", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/setup" {
		t.Fatalf("unauth /admin/ = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp = e.request(t, http.MethodGet, "/admin/setup", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET setup = %d", resp.StatusCode)
	}

	// Missing CSRF token.
	resp = e.request(t, http.MethodPost, "/admin/setup", url.Values{
		"username":         {"admin"},
		"password":         {"correct-horse-9"},
		"password_confirm": {"correct-horse-9"},
	})
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without csrf = %d, want 403", resp.StatusCode)
	}

	// Cross-origin request is rejected even with a token.
	resp = e.request(t, http.MethodGet, "/admin/setup", nil)
	readBody(t, resp)
	form := e.form(t, map[string]string{
		"username":         "admin",
		"password":         "correct-horse-9",
		"password_confirm": "correct-horse-9",
	})
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/admin/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://evil.test")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("cross-origin post: %v", err)
	}
	readBody(t, resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST = %d, want 403", resp.StatusCode)
	}

	// Weak passwords are rejected by the handler, not just the browser.
	resp = e.request(t, http.MethodGet, "/admin/setup", nil)
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/setup", e.form(t, map[string]string{
		"username":         "admin",
		"password":         "short",
		"password_confirm": "short",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("weak password setup = %d, want 400", resp.StatusCode)
	}

	e.setupAdmin(t, "admin", "correct-horse-9")

	resp = e.request(t, http.MethodGet, "/admin/", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "测试博客") || !strings.Contains(body, "简记") {
		t.Error("dashboard missing site or theme info")
	}

	resp = e.request(t, http.MethodPost, "/admin/setup", e.form(t, map[string]string{
		"username":         "admin2",
		"password":         "correct-horse-9",
		"password_confirm": "correct-horse-9",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/" {
		t.Fatalf("second setup = %d %q, want redirect to /admin/", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Logout invalidates the session.
	resp = e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("logout = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = e.request(t, http.MethodGet, "/admin/", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/admin/login") {
		t.Fatalf("after logout /admin/ = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestLoginAndRateLimit(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	resp := e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)

	resp = e.request(t, http.MethodGet, "/admin/login", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET login = %d", resp.StatusCode)
	}

	for i := 0; i < 5; i++ {
		resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
			"username": "admin",
			"password": "wrong-password",
			"next":     "/admin/",
		}))
		readBody(t, resp)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("bad login %d = %d, want 401", i+1, resp.StatusCode)
		}
	}

	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin",
		"password": "correct-horse-9",
		"next":     "/admin/",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("login after limit = %d, want 429", resp.StatusCode)
	}
}

func TestLoginSuccess(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	resp := e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)

	resp = e.request(t, http.MethodGet, "/admin/login", nil)
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin",
		"password": "correct-horse-9",
		"next":     "/admin/",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/" {
		t.Fatalf("login = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = e.request(t, http.MethodGet, "/admin/", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard after login = %d", resp.StatusCode)
	}
}

func TestThemeReload(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")

	resp := e.request(t, http.MethodPost, "/admin/theme/reload", e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("theme reload = %d", resp.StatusCode)
	}
	location := resp.Header.Get("Location")
	if !strings.HasPrefix(location, "/admin/?notice=") {
		t.Fatalf("theme reload location = %q", location)
	}
	resp = e.request(t, http.MethodGet, location, nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "主题已重新解析") {
		t.Errorf("reload notice = %d", resp.StatusCode)
	}
}
