package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const csrfCookieName = "blog_csrf"

type csrfKey struct{}

func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(csrfCookieName)
		token := ""
		if err == nil {
			token = cookie.Value
		}

		unsafe := !isSafeMethod(r.Method)
		if unsafe {
			if token == "" || !sameOrigin(r) || !validCSRF(r, token) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
		} else if token == "" {
			token = newCSRFToken()
			http.SetCookie(w, &http.Cookie{
				Name:     csrfCookieName,
				Value:    token,
				Path:     "/",
				MaxAge:   int((24 * time.Hour).Seconds()),
				Expires:  time.Now().Add(24 * time.Hour),
				HttpOnly: true,
				Secure:   s.cfg.SecureCookies(),
				SameSite: http.SameSiteLaxMode,
			})
		}

		ctx := context.WithValue(r.Context(), csrfKey{}, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func csrfToken(r *http.Request) string {
	v, _ := r.Context().Value(csrfKey{}).(string)
	return v
}

func newCSRFToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("csrf token: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func validCSRF(r *http.Request, cookieToken string) bool {
	sent := r.Header.Get("X-CSRF-Token")
	if sent == "" {
		// Multipart bodies must authenticate with the header so the CSRF
		// check never buffers an upload before the size limit applies.
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			return false
		}
		_ = r.ParseForm()
		sent = r.FormValue("csrf_token")
	}
	if sent == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sent), []byte(cookieToken)) == 1
}

func sameOrigin(r *http.Request) bool {
	for _, header := range []string{"Origin", "Referer"} {
		raw := r.Header.Get(header)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}
