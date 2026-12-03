package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("已退出预览。"), http.StatusSeeOther)
}
