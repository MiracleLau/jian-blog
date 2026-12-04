package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"myblog/internal/auth"
)

func (e *testEnv) enableTOTP(t *testing.T) string {
	t.Helper()
	resp := e.request(t, http.MethodPost, "/admin/settings/totp/start", e.form(t, nil))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("totp start = %d", resp.StatusCode)
	}
	var secret string
	if err := e.db.Raw("SELECT value FROM settings WHERE key = 'totp_pending'").Scan(&secret).Error; err != nil {
		t.Fatal(err)
	}
	if secret == "" {
		t.Fatal("pending totp secret not stored")
	}
	code, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost, "/admin/settings/totp/enable", e.form(t, map[string]string{"code": code}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("totp enable = %d", resp.StatusCode)
	}
	return secret
}

func TestTOTPLoginFlow(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	secret := e.enableTOTP(t)

	resp := e.request(t, http.MethodGet, "/admin/settings", nil)
	body := readBody(t, resp)
	if !strings.Contains(body, "当前已启用") {
		t.Fatal("settings page does not show enabled state")
	}
	if strings.Contains(body, secret) {
		t.Fatal("settings page leaks the secret after enabling")
	}

	resp = e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)

	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin", "password": "correct-horse-9",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "/admin/login/totp") {
		t.Fatalf("password login = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp.Header.Get("Set-Cookie") == "" {
		t.Error("pending totp cookie not set")
	}

	resp = e.request(t, http.MethodGet, "/admin/login/totp", nil)
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "验证码") {
		t.Fatalf("totp page = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/login/totp", e.form(t, map[string]string{"code": "000000"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong totp = %d, want 401", resp.StatusCode)
	}

	code, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp = e.request(t, http.MethodPost, "/admin/login/totp", e.form(t, map[string]string{"code": code}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("correct totp = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodGet, "/admin/", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin after totp = %d", resp.StatusCode)
	}
}

func TestTOTPDisableRequiresPassword(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	e.enableTOTP(t)

	resp := e.request(t, http.MethodPost, "/admin/settings/totp/disable", e.form(t, map[string]string{"password": "wrong"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("disable with wrong password = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/settings/totp/disable", e.form(t, map[string]string{"password": "correct-horse-9"}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("disable = %d", resp.StatusCode)
	}

	resp = e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin", "password": "correct-horse-9",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther || strings.Contains(resp.Header.Get("Location"), "totp") {
		t.Fatalf("login after disable = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestTOTPRejectsTamperedPendingCookie(t *testing.T) {
	e := newEnv(t, 5)
	e.setupAdmin(t, "admin", "correct-horse-9")
	e.enableTOTP(t)

	resp := e.request(t, http.MethodPost, "/admin/logout", e.form(t, nil))
	readBody(t, resp)
	resp = e.request(t, http.MethodPost, "/admin/login", e.form(t, map[string]string{
		"username": "admin", "password": "correct-horse-9",
	}))
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("password login = %d", resp.StatusCode)
	}

	u, _ := url.Parse(e.ts.URL)
	u.Path = "/admin/login/totp"
	jar := testCookieJar{cookies: map[string]*http.Cookie{}}
	for _, c := range e.jar.Cookies(u) {
		jar.cookies[c.Name] = c
	}
	if jar.cookies["blog_totp_pending"] == nil {
		t.Fatal("pending cookie not found")
	}
	jar.cookies["blog_totp_pending"].Value += "x"
	e.jar = &jar
	e.client.Jar = &jar
	resp = e.request(t, http.MethodGet, "/admin/login/totp", nil)
	readBody(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("tampered pending cookie = %d, want redirect", resp.StatusCode)
	}
}

type testCookieJar struct{ cookies map[string]*http.Cookie }

func (j *testCookieJar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		j.cookies[c.Name] = c
	}
}

func (j *testCookieJar) Cookies(_ *url.URL) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(j.cookies))
	for _, c := range j.cookies {
		out = append(out, c)
	}
	return out
}
