package web

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"myblog/internal/model"
	webassets "myblog/web"
)

type adminPage struct {
	Title        string
	Active       string
	User         *model.User
	CSRF         string
	BuildVersion string
	Error        string
	Notice       string
	ThemeName    string
	ThemeVersion string
	SiteTitle    string
	SiteSubtitle string
	Next         string
	TOTP         bool
}

type adminRenderer struct {
	pages map[string]*template.Template
}

// adminTemplates lists every admin page and the layout it uses.
var adminTemplates = map[string]string{
	"setup":      "auth",
	"login":      "auth",
	"dashboard":  "layout",
	"contents":   "layout",
	"categories": "layout",
	"editor":     "layout",
	"media":      "layout",
	"theme":      "layout",
	"menus":      "layout",
	"widgets":    "layout",
	"backup":     "layout",
	"settings":   "layout",
	"notfound":   "layout",
}

func newAdminRenderer() (*adminRenderer, error) {
	funcs := template.FuncMap{
		"eq":         func(a, b string) bool { return a == b },
		"statusText": statusText,
		"kindText":   kindText,
		"shortDate": func(t time.Time) string {
			if t.IsZero() {
				return "—"
			}
			return t.Local().Format("2006-01-02 15:04")
		},
	}
	r := &adminRenderer{pages: make(map[string]*template.Template, len(adminTemplates))}
	for page, layout := range adminTemplates {
		tmpl, err := template.New(page).Funcs(funcs).ParseFS(
			webassets.FS,
			"admin/templates/"+layout+".html",
			"admin/templates/"+page+".html",
		)
		if err != nil {
			return nil, fmt.Errorf("parse admin template %s: %w", page, err)
		}
		r.pages[page] = tmpl
	}
	return r, nil
}

func statusText(status string) string {
	switch status {
	case model.StatusPublished:
		return "已发布"
	case model.StatusScheduled:
		return "定时"
	default:
		return "草稿"
	}
}

func kindText(kind string) string {
	if kind == model.KindPage {
		return "页面"
	}
	return "文章"
}

func (r *adminRenderer) render(w http.ResponseWriter, status int, page string, data any) {
	tmpl, ok := r.pages[page]
	if !ok {
		http.Error(w, "admin page not found", http.StatusInternalServerError)
		return
	}
	layout := adminTemplates[page]
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, layout, data); err != nil {
		http.Error(w, "admin render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
