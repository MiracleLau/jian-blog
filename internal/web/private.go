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

	"myblog/internal/auth"
	"myblog/internal/model"
	"myblog/internal/version"
)

const unlockTTL = 24 * time.Hour

func unlockCookieName(id uint) string {
	return "blog_unlock_" + strconv.FormatUint(uint64(id), 10)
}

func (s *Server) unlockSignature(item *model.Content, expires int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	fmt.Fprintf(mac, "unlock:%d:%d:%s", item.ID, expires, item.PasswordHash)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) contentUnlocked(r *http.Request, item *model.Content) bool {
	cookie, err := r.Cookie(unlockCookieName(item.ID))
	if err != nil || cookie.Value == "" {
		return false
	}
	expiresRaw, signature, ok := strings.Cut(cookie.Value, ".")
	if !ok {
		return false
	}
	expires, err := strconv.ParseInt(expiresRaw, 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return false
	}
	return hmac.Equal([]byte(signature), []byte(s.unlockSignature(item, expires)))
}

func (s *Server) setContentUnlocked(w http.ResponseWriter, item *model.Content) {
	expires := time.Now().Add(unlockTTL)
	value := strconv.FormatInt(expires.Unix(), 10) + "." + s.unlockSignature(item, expires.Unix())
	http.SetCookie(w, &http.Cookie{
		Name:     unlockCookieName(item.ID),
		Value:    value,
		Path:     "/",
		MaxAge:   int(unlockTTL.Seconds()),
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

// gateContent enforces article visibility. It returns false when a response
// was already written (login redirect or password page).
func (s *Server) gateContent(w http.ResponseWriter, r *http.Request, item *model.Content, bypass bool) bool {
	if bypass {
		return true
	}
	switch item.Visibility {
	case model.VisibilityPrivate:
		user, _, ok := s.sessions.Lookup(r.Context(), r)
		if !ok {
			next := r.URL.RequestURI()
			http.Redirect(w, r, "/admin/login?next="+url.QueryEscape(next), http.StatusSeeOther)
			return false
		}
		if user.ID != item.AuthorID {
			s.handleNotFound(w, r)
			return false
		}
	case model.VisibilityPassword:
		if !s.contentUnlocked(r, item) {
			s.renderPasswordPage(w, r, item, "", http.StatusOK)
			return false
		}
	}
	if item.Visibility != "" && item.Visibility != model.VisibilityPublic {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
	}
	return true
}

func (s *Server) renderPasswordPage(w http.ResponseWriter, r *http.Request, item *model.Content, message string, status int) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
	data := publicData{
		SiteTitle:   s.siteTitle(r),
		Title:       item.Title,
		Description: "这篇文章受密码保护。",
		Canonical:   s.cfg.BaseURL + item.Path,
		Year:        time.Now().Year(),
		Version:     version.Version,
		ContentID:   item.ID,
		Error:       message,
		Status:      status,
		Post:        &themePost{Title: item.Title, Path: item.Path, Kind: item.Kind},
	}
	s.renderThemeCandidates(w, r, []string{"password"}, data)
}

func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	item, err := s.content.Get(r.Context(), id)
	if err != nil || item.Visibility != model.VisibilityPassword {
		http.NotFound(w, r)
		return
	}
	published, err := s.content.PublishedByPath(r.Context(), item.Path)
	if err != nil || published.ID != item.ID {
		http.NotFound(w, r)
		return
	}

	key := "unlock|" + auth.ClientIP(r) + "|" + strconv.FormatUint(uint64(item.ID), 10)
	if s.limiter != nil && !s.limiter.Allowed(key) {
		s.renderPasswordPage(w, r, item, "尝试次数过多，请 15 分钟后再试。", http.StatusTooManyRequests)
		return
	}
	if !auth.VerifyPassword(r.FormValue("password"), item.PasswordHash) {
		if s.limiter != nil {
			s.limiter.Fail(key)
		}
		s.renderPasswordPage(w, r, item, "密码不正确。", http.StatusUnauthorized)
		return
	}
	if s.limiter != nil {
		s.limiter.Reset(key)
	}
	s.setContentUnlocked(w, item)
	http.Redirect(w, r, item.Path, http.StatusSeeOther)
}
