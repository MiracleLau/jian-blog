package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	contentstore "myblog/internal/content"
	"myblog/internal/menu"
	"myblog/internal/model"
	"myblog/internal/theme"
	"myblog/internal/version"
)

type publicData struct {
	SiteTitle    string
	SiteSubtitle string
	Title        string
	Description  string
	Canonical    string
	Year         int
	Version      string
	Content      template.HTML
	Post         *themePost
	Posts        []themePost
	Menu         []themeNavItem
	FooterMenu   []themeNavItem
	Page         int
	TotalPages   int
	PrevURL      string
	NextURL      string
	Query        string
	JSONLD       template.JS
	Nonce        string
	CSRF         string
	ContentID    uint
	Error        string
	Status       int
	Options      map[string]any
	Widgets      map[string][]themeWidget
	RawHTML      bool
}

type themeNavItem struct {
	Title    string
	URL      string
	Active   bool
	Children []themeNavItem
}

type themePost struct {
	Title       string
	Path        string
	Summary     string
	Date        string
	Kind        string
	Cover       string
	ReadingTime int
	Category    *themeTaxonomy
	Tags        []themeTaxonomy
	TOC         []themeTOCItem
}

type themeTaxonomy struct {
	Name string
	Slug string
}

type themeTOCItem struct {
	Level int
	ID    string
	Text  string
}

func (s *Server) siteTitle(r *http.Request) string {
	title, err := s.settings.Get(r.Context(), "site_title", "我的博客")
	if err != nil {
		s.log.Error("read site title", "error", err)
		return "我的博客"
	}
	return title
}

const defaultSiteSubtitle = "一个安静的角落，用来写点东西。"

func (s *Server) siteSubtitle(r *http.Request) string {
	subtitle, err := s.settings.Get(r.Context(), "site_subtitle", defaultSiteSubtitle)
	if err != nil {
		s.log.Error("read site subtitle", "error", err)
		return defaultSiteSubtitle
	}
	return subtitle
}

func (s *Server) siteDescription(r *http.Request) string {
	description, err := s.settings.Get(r.Context(), "site_description", "")
	if err != nil {
		s.log.Error("read site description", "error", err)
		return ""
	}
	return description
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	pageNo := 1
	if raw := r.PathValue("n"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			s.handleNotFound(w, r)
			return
		}
		pageNo = parsed
	}

	result, err := s.content.List(r.Context(), contentstore.ListFilter{
		Kind:          model.KindPost,
		PublishedOnly: true,
		PinnedFirst:   true,
		Page:          pageNo,
		PerPage:       10,
	})
	if err != nil {
		s.log.Error("list home", "error", err)
		s.renderError(w, http.StatusInternalServerError, "页面渲染失败")
		return
	}
	totalPages := int((result.Total + int64(result.PerPage) - 1) / int64(result.PerPage))
	if totalPages < 1 {
		totalPages = 1
	}
	if pageNo > totalPages && result.Total > 0 {
		s.handleNotFound(w, r)
		return
	}

	data := publicData{
		SiteTitle:   s.siteTitle(r),
		Description: s.siteDescription(r),
		Canonical:   s.cfg.BaseURL + "/",
		Year:        time.Now().Year(),
		Version:     version.Version,
		Page:        result.Page,
		TotalPages:  totalPages,
		Posts:       make([]themePost, 0, len(result.Items)),
	}
	for i := range result.Items {
		data.Posts = append(data.Posts, s.themePost(&result.Items[i]))
	}
	if result.Page > 1 {
		data.PrevURL = fmt.Sprintf("/page/%d", result.Page-1)
	}
	if result.Page < totalPages {
		data.NextURL = fmt.Sprintf("/page/%d", result.Page+1)
	}
	s.renderThemeCandidates(w, r, []string{"home", "index"}, data)
}

// handleCatchAll resolves content paths, then redirects, then 404.
func (s *Server) handleCatchAll(w http.ResponseWriter, r *http.Request) {
	normalized, err := contentstore.NormalizePath(r.URL.Path)
	if err == nil {
		item, lookupErr := s.content.PublishedByPath(r.Context(), normalized)
		if lookupErr == nil {
			s.renderContent(w, r, item, false)
			return
		}
		if !errors.Is(lookupErr, contentstore.ErrNotFound) {
			s.log.Error("lookup content", "error", lookupErr, "path", normalized)
		}
		if redirect, redirectErr := s.content.RedirectFor(r.Context(), normalized); redirectErr == nil {
			target := redirect.ToPath
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, redirect.Code)
			return
		}
	}
	s.handleNotFound(w, r)
}

func (s *Server) renderContent(w http.ResponseWriter, r *http.Request, item *model.Content, bypass bool) {
	if !s.gateContent(w, r, item, bypass) {
		return
	}
	slug := path.Base(item.Path)
	var candidates []string
	if item.Kind == model.KindPage {
		if item.Template != "" {
			file := item.Template
			if page, ok := s.requestTheme(r).Manifest.PageTemplates[item.Template]; ok {
				file = page.File
			}
			candidates = append(candidates, strings.TrimSuffix(file, ".html"))
		}
		candidates = append(candidates, "page-"+slug, "page", "single-"+slug, "single", "index")
	} else {
		candidates = append(candidates, "single-"+slug, "single", "index")
	}
	post := s.themePost(item)
	// The generated excerpt is for lists; the article body follows it here.
	if strings.TrimSpace(item.Summary) == "" {
		post.Summary = ""
	}
	post.ReadingTime = readingMinutes(item.Text)
	post.TOC = parseTOC(item.TOCJSON)
	if item.CategoryID != nil {
		if category, err := s.content.CategoryByID(r.Context(), *item.CategoryID); err == nil {
			post.Category = &themeTaxonomy{Name: category.Name, Slug: category.Slug}
		}
	}
	if tags, err := s.content.TagsFor(r.Context(), item.ID); err == nil {
		for _, tag := range tags {
			post.Tags = append(post.Tags, themeTaxonomy{Name: tag.Name, Slug: tag.Slug})
		}
	}
	data := publicData{
		SiteTitle:   s.siteTitle(r),
		Title:       item.Title,
		Description: post.Summary,
		Canonical:   s.cfg.BaseURL + item.Path,
		Year:        time.Now().Year(),
		Version:     version.Version,
		Content:     template.HTML(item.HTML),
		Post:        &post,
		JSONLD:      s.articleJSONLD(item),
		RawHTML:     item.Format == model.FormatHTML,
	}
	s.renderThemeCandidates(w, r, candidates, data)
}

func (s *Server) renderTheme(w http.ResponseWriter, r *http.Request, templateName string, data publicData) {
	s.renderThemeCandidates(w, r, []string{templateName}, data)
}

func (s *Server) renderThemeCandidates(w http.ResponseWriter, r *http.Request, candidates []string, data publicData) {
	th := s.requestTheme(r)
	if th == nil {
		s.renderError(w, http.StatusInternalServerError, "主题不可用")
		return
	}
	previewing := ""
	if slug, ok := s.previewSlug(r); ok && slug == th.Slug {
		previewing = slug
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	resolved := resolveTemplate(th, candidates)
	if resolved == "" {
		s.renderError(w, http.StatusInternalServerError, "主题缺少模板")
		return
	}
	if data.Menu == nil {
		data.Menu = s.navMenu(r, "primary")
	}
	if data.FooterMenu == nil {
		data.FooterMenu = s.navMenu(r, "footer")
	}
	data.SiteSubtitle = s.siteSubtitle(r)
	data.CSRF = csrfToken(r)
	data.Nonce = nonceFromContext(r.Context())
	options := map[string]any{}
	if s.options != nil && len(th.Manifest.Options) > 0 {
		values, err := s.options.Values(r.Context(), th.Slug, th.Manifest.Options)
		if err != nil {
			s.log.Error("read theme options", "error", err, "theme", th.Slug)
		} else {
			options = values
		}
	}
	data.Options = options
	data.Widgets = s.widgetAreas(r.Context(), r, th)
	areas := data.Widgets
	if data.RawHTML || hasCustomWidget(areas) {
		w.Header().Set("Content-Security-Policy", customCSP)
	}
	body, err := th.RenderFuncs(resolved, data, template.FuncMap{
		"themeOption": func(key string) any { return options[key] },
		"widgets":     func(area string) []themeWidget { return areas[area] },
		"widgetArea": func(area string) template.HTML {
			var b strings.Builder
			for _, item := range areas[area] {
				b.WriteString(`<section class="widget widget-` + template.HTMLEscapeString(item.Type) + `">`)
				if item.Title != "" {
					b.WriteString(`<h2>` + template.HTMLEscapeString(item.Title) + `</h2>`)
				}
				b.WriteString(string(item.HTML))
				b.WriteString(`</section>`)
			}
			return template.HTML(b.String())
		},
	})
	if err != nil {
		s.log.Error("render theme", "error", err, "theme", th.Slug, "template", resolved)
		s.renderError(w, http.StatusInternalServerError, "页面渲染失败")
		return
	}
	if th.Lua != nil {
		env := map[string]string{"path": r.URL.Path, "title": data.Title}
		if data.Post != nil {
			env["kind"] = data.Post.Kind
		}
		expanded, luaErr := th.Lua.Expand(r.Context(), string(body), env)
		if luaErr != nil {
			s.log.Warn("theme lua", "error", luaErr, "theme", th.Slug)
		} else {
			body = []byte(expanded)
		}
	}
	if previewing != "" {
		body = injectPreviewBar(body, r, previewing)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		if previewing != "" {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
	}
	if data.Status != 0 {
		w.WriteHeader(data.Status)
	}
	_, _ = w.Write(body)
}

func (s *Server) articleJSONLD(item *model.Content) template.JS {
	type article struct {
		Context       string `json:"@context"`
		Type          string `json:"@type"`
		Headline      string `json:"headline"`
		Description   string `json:"description,omitempty"`
		DatePublished string `json:"datePublished,omitempty"`
		DateModified  string `json:"dateModified,omitempty"`
		URL           string `json:"url"`
	}
	entry := article{
		Context:      "https://schema.org",
		Type:         "BlogPosting",
		Headline:     item.Title,
		Description:  item.Summary,
		DateModified: item.UpdatedAt.UTC().Format(time.RFC3339),
		URL:          s.cfg.BaseURL + item.Path,
	}
	if item.Kind == model.KindPage {
		entry.Type = "WebPage"
	}
	if item.PublishedAt != nil {
		entry.DatePublished = item.PublishedAt.UTC().Format(time.RFC3339)
	} else if !item.CreatedAt.IsZero() {
		entry.DatePublished = item.CreatedAt.UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return ""
	}
	return template.JS(raw)
}

func resolveTemplate(th *theme.Theme, candidates []string) string {
	for _, name := range candidates {
		if th.HasTemplate(name) {
			return name
		}
	}
	return ""
}

func hasCustomWidget(areas map[string][]themeWidget) bool {
	for _, items := range areas {
		for _, item := range items {
			if item.Type == "custom" {
				return true
			}
		}
	}
	return false
}

func (s *Server) navMenu(r *http.Request, slug string) []themeNavItem {
	items, err := s.menus.Tree(r.Context(), slug)
	if err != nil {
		s.log.Error("read menu", "error", err, "slug", slug)
		return nil
	}
	result := navItems(items, r.URL.Path)
	if len(result) == 0 && slug == "primary" {
		result = append(result, themeNavItem{Title: "首页", URL: "/", Active: r.URL.Path == "/"})
	}
	return result
}

func navItems(items []menu.Item, current string) []themeNavItem {
	result := make([]themeNavItem, 0, len(items))
	for _, item := range items {
		target := item.URL
		if index := strings.IndexAny(target, "?#"); index >= 0 {
			target = target[:index]
		}
		node := themeNavItem{
			Title:    item.Title,
			URL:      item.URL,
			Active:   strings.HasPrefix(item.URL, "/") && target == current,
			Children: navItems(item.Children, current),
		}
		for _, child := range node.Children {
			if child.Active {
				node.Active = true
			}
		}
		result = append(result, node)
	}
	return result
}

func (s *Server) themePost(item *model.Content) themePost {
	date := item.CreatedAt.Local().Format("2006-01-02")
	if item.PublishedAt != nil {
		date = item.PublishedAt.Local().Format("2006-01-02")
	}
	summary := strings.TrimSpace(item.Summary)
	if summary == "" {
		summary = excerpt(item.Text, 120)
	}
	return themePost{
		Title:   item.Title,
		Path:    item.Path,
		Summary: summary,
		Date:    date,
		Kind:    item.Kind,
		Cover:   coverFor(item),
	}
}

func excerpt(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

// readingMinutes estimates reading time at roughly 300 runes per minute.
func readingMinutes(text string) int {
	runes := len([]rune(strings.TrimSpace(text)))
	if runes == 0 {
		return 0
	}
	minutes := (runes + 299) / 300
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

// parseTOC turns the stored TOC JSON into theme items; malformed data is ignored.
func parseTOC(raw string) []themeTOCItem {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var stored []struct {
		Level int    `json:"level"`
		ID    string `json:"id"`
		Text  string `json:"text"`
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil
	}
	items := make([]themeTOCItem, 0, len(stored))
	for _, item := range stored {
		if item.ID == "" || item.Text == "" {
			continue
		}
		items = append(items, themeTOCItem{Level: item.Level, ID: item.ID, Text: item.Text})
	}
	return items
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": version.Version,
	})
}

func (s *Server) handleThemeAsset(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rest := r.PathValue("path")
	th := s.requestTheme(r)
	if th == nil || slug != th.Slug || rest == "" {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean("/" + rest)
	if clean == "/" || strings.Contains(clean, "..") {
		http.NotFound(w, r)
		return
	}
	file, err := th.Assets.Open(strings.TrimPrefix(clean, "/"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		s.log.Error("open theme asset", "error", err, "path", rest)
		http.Error(w, "asset error", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		s.log.Error("read theme asset", "error", err, "path", rest)
		http.Error(w, "asset error", http.StatusInternalServerError)
		return
	}
	if version := r.URL.Query().Get("v"); version != "" && version == th.AssetHashes[strings.TrimPrefix(clean, "/")] {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), bytes.NewReader(data))
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	th := s.requestTheme(r)
	if th != nil && th.HasTemplate("404") {
		data := publicData{
			SiteTitle:    s.siteTitle(r),
			SiteSubtitle: s.siteSubtitle(r),
			Title:        "404",
			Year:         time.Now().Year(),
			Version:      version.Version,
			Nonce:        nonceFromContext(r.Context()),
			CSRF:         csrfToken(r),
		}
		body, err := th.Render("404", data)
		if err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(body)
			return
		}
		s.log.Error("render 404", "error", err)
	}
	s.renderError(w, http.StatusNotFound, "这一页不在这里。")
}

const errorPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%d</title>
<style>
  :root { color-scheme: light dark; }
  body { margin: 0; min-height: 100vh; display: grid; place-items: center;
         font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", sans-serif;
         background: #FDFCF9; color: #23262A; }
  main { text-align: center; padding: 24px; }
  h1 { font-size: 56px; font-weight: 500; margin: 0 0 8px; letter-spacing: -0.02em; }
  p { color: #6E747D; margin: 0 0 24px; }
  a { color: #416B5B; }
  @media (prefers-color-scheme: dark) {
    body { background: #1B1F22; color: #E9E5DC; }
    p { color: #A8AEAD; }
    a { color: #8FB7A5; }
  }
</style>
</head>
<body><main><h1>%d</h1><p>%s</p><a href="/">返回首页</a></main></body>
</html>`

func (s *Server) renderError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, errorPage, status, status, template.HTMLEscapeString(message))
}
