package web

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"myblog/internal/theme"
)

const (
	themePreviewCookie = "blog_theme_preview"
	themePreviewTTL    = time.Hour
)

func (s *Server) themePreviewSignature(slug string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	fmt.Fprintf(mac, "theme-preview:%s:%d", slug, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

// previewSlug returns the signed preview theme from the cookie, if valid.
// Only the browser that started the preview sees the other theme; other
// visitors keep the active theme.
func (s *Server) previewSlug(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(themePreviewCookie)
	if err != nil || cookie.Value == "" {
		return "", false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 {
		return "", false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return "", false
	}
	expected := s.themePreviewSignature(parts[0], expires)
	if !hmac.Equal([]byte(parts[2]), []byte(expected)) {
		return "", false
	}
	return parts[0], true
}

func (s *Server) setThemePreview(w http.ResponseWriter, slug string) {
	expires := time.Now().Add(themePreviewTTL)
	value := fmt.Sprintf("%s.%d.%s", slug, expires.Unix(), s.themePreviewSignature(slug, expires.Unix()))
	http.SetCookie(w, &http.Cookie{
		Name:     themePreviewCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   int(themePreviewTTL.Seconds()),
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearThemePreview(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     themePreviewCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

// requestTheme is the theme for this request: the signed preview theme when
// present, otherwise the active theme.
func (s *Server) requestTheme(r *http.Request) *theme.Theme {
	current := s.themes.Current()
	slug, ok := s.previewSlug(r)
	if !ok || current == nil || current.Slug == slug {
		return current
	}
	s.previewMu.RLock()
	cached := s.previewThemes[slug]
	s.previewMu.RUnlock()
	if cached != nil {
		return cached
	}
	loaded, err := s.themes.Load(slug)
	if err != nil {
		s.log.Warn("theme preview load", "error", err, "slug", slug)
		return current
	}
	s.previewMu.Lock()
	if s.previewThemes == nil {
		s.previewThemes = map[string]*theme.Theme{}
	}
	s.previewThemes[slug] = loaded
	s.previewMu.Unlock()
	return loaded
}

func (s *Server) handleThemePreview(w http.ResponseWriter, r *http.Request) {
	slug := r.FormValue("slug")
	if _, err := s.themes.Load(slug); err != nil {
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("无法预览："+err.Error()), http.StatusSeeOther)
		return
	}
	s.setThemePreview(w, slug)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleThemePreviewStop(w http.ResponseWriter, r *http.Request) {
	s.clearThemePreview(w)
	back := r.FormValue("back")
	if back == "" || !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.Contains(back, "\\") {
		back = "/admin/theme?notice=" + url.QueryEscape("已退出预览。")
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// injectPreviewBar adds a fixed bar to every page rendered while a theme
// preview is active, so the previewing browser always has a way out. The
// preview cookie otherwise lasts an hour and is invisible on the site.
func injectPreviewBar(body []byte, r *http.Request, slug string) []byte {
	bar := `<div class="theme-preview-bar" role="status">` +
		`<span>正在预览主题 <b>` + html.EscapeString(slug) + `</b>，仅当前浏览器可见。</span>` +
		`<form method="post" action="/admin/theme/preview/stop">` +
		`<input type="hidden" name="csrf_token" value="` + html.EscapeString(csrfToken(r)) + `">` +
		`<input type="hidden" name="back" value="` + html.EscapeString(r.URL.RequestURI()) + `">` +
		`<button type="submit">退出预览</button>` +
		`</form>` +
		`</div>` +
		`<style>.theme-preview-bar{position:fixed;left:0;right:0;bottom:0;z-index:2147483647;` +
		`display:flex;align-items:center;justify-content:center;gap:14px;flex-wrap:wrap;` +
		`padding:10px 16px;background:#23262a;color:#fdfcf9;` +
		`font:13px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}` +
		`.theme-preview-bar form{margin:0}` +
		`.theme-preview-bar button{border:1px solid #fdfcf9;background:transparent;color:inherit;` +
		`font:inherit;padding:4px 10px;border-radius:999px;cursor:pointer}` +
		`.theme-preview-bar button:hover{background:#fdfcf9;color:#23262a}</style>`

	lower := bytes.ToLower(body)
	if idx := bytes.LastIndex(lower, []byte("</body>")); idx >= 0 {
		out := make([]byte, 0, len(body)+len(bar))
		out = append(out, body[:idx]...)
		out = append(out, bar...)
		out = append(out, body[idx:]...)
		return out
	}
	return append(body, bar...)
}
