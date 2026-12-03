package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"myblog/internal/auth"
)

// setupDone reports whether an administrator has been created.
func (s *Server) setupDone(ctx context.Context) bool {
	var count int64
	if err := s.db.WithContext(ctx).Table("users").Count(&count).Error; err != nil {
		s.log.Error("count users", "error", err)
		return false
	}
	return count > 0
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, session, ok := s.sessions.Lookup(r.Context(), r)
		if !ok {
			if !s.setupDone(r.Context()) {
				http.Redirect(w, r, "/admin/setup", http.StatusSeeOther)
				return
			}
			next := "/admin/"
			if r.URL.Path != "/admin/" {
				next = r.URL.RequestURI()
			}
			http.Redirect(w, r, "/admin/login?next="+url.QueryEscape(next), http.StatusSeeOther)
			return
		}
		next(w, r.WithContext(auth.WithSession(r.Context(), user, session)))
	}
}

func (s *Server) guestOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := s.sessions.Lookup(r.Context(), r); ok {
			http.Redirect(w, r, "/admin/", http.StatusSeeOther)
			return
		}
		if !s.setupDone(r.Context()) && r.URL.Path != "/admin/setup" {
			http.Redirect(w, r, "/admin/setup", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// safeNext keeps post-login redirects on this site.
func safeNext(raw string) string {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/admin/"
	}
	return raw
}
