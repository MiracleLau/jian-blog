package web

import (
	"context"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"myblog/internal/content"
	"myblog/internal/model"
	"myblog/internal/theme"
	"myblog/internal/widget"
)

type themeWidget struct {
	Type  string
	Title string
	HTML  template.HTML
	Links []themeWidgetLink
}

type themeWidgetLink struct {
	Title string
	URL   string
	Meta  string
}

var widgetLabels = map[string]string{
	"recent_posts": "最新文章",
	"categories":   "分类",
	"tags":         "标签",
	"links":        "链接",
	"custom":       "自定义内容",
}

func (s *Server) widgetAreas(ctx context.Context, r *http.Request, th *theme.Theme) map[string][]themeWidget {
	areas := make(map[string][]themeWidget)
	if s.widgets == nil {
		return areas
	}
	items, err := s.widgets.List(ctx, true)
	if err != nil {
		s.log.Error("list widgets", "error", err)
		return areas
	}
	for _, item := range items {
		entry, err := s.buildWidget(ctx, r, th, item)
		if err != nil {
			s.log.Error("build widget", "error", err, "type", item.Type)
			continue
		}
		areas[item.Area] = append(areas[item.Area], entry)
	}
	return areas
}

func (s *Server) buildWidget(ctx context.Context, r *http.Request, th *theme.Theme, item widget.Widget) (themeWidget, error) {
	entry := themeWidget{Type: item.Type, Title: strings.TrimSpace(item.Title)}
	if entry.Title == "" {
		entry.Title = widgetLabels[item.Type]
	}
	switch item.Type {
	case "recent_posts":
		result, err := s.content.List(ctx, content.ListFilter{
			Kind: model.KindPost, PublishedOnly: true, Page: 1, PerPage: 5,
		})
		if err != nil {
			return entry, err
		}
		for i := range result.Items {
			entry.Links = append(entry.Links, themeWidgetLink{
				Title: result.Items[i].Title, URL: result.Items[i].Path,
				Meta: result.Items[i].CreatedAt.Local().Format("2006-01-02"),
			})
		}
	case "categories":
		items, err := s.content.Categories(ctx)
		if err != nil {
			return entry, err
		}
		for _, category := range items {
			entry.Links = append(entry.Links, themeWidgetLink{
				Title: category.Name, URL: "/category/" + category.Slug,
			})
		}
	case "tags":
		items, err := s.content.Tags(ctx)
		if err != nil {
			return entry, err
		}
		for _, tag := range items {
			entry.Links = append(entry.Links, themeWidgetLink{
				Title: tag.Name, URL: "/tag/" + tag.Slug,
			})
		}
	case "links":
		for _, line := range strings.Split(item.Config, "\n") {
			title, target, ok := strings.Cut(line, "|")
			if !ok {
				continue
			}
			title, target = strings.TrimSpace(title), strings.TrimSpace(target)
			if title == "" || target == "" {
				continue
			}
			if !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
				continue
			}
			entry.Links = append(entry.Links, themeWidgetLink{Title: title, URL: target})
		}
	}

	if override, err := th.RenderWidget(item.Type, entry); err != nil {
		s.log.Error("render widget template", "error", err, "type", item.Type)
	} else if override != "" {
		entry.HTML = template.HTML(override)
		return entry, nil
	}

	if item.Type == "custom" {
		entry.HTML = template.HTML(item.Config)
		return entry, nil
	}

	var b strings.Builder
	if len(entry.Links) == 0 {
		b.WriteString(`<p class="widget-empty">暂无内容。</p>`)
	} else {
		b.WriteString(`<ul class="widget-list">`)
		for _, link := range entry.Links {
			b.WriteString(`<li><a href="` + html.EscapeString(link.URL) + `">` + html.EscapeString(link.Title) + `</a>`)
			if link.Meta != "" {
				b.WriteString(` <span class="widget-meta">` + html.EscapeString(link.Meta) + `</span>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}
	entry.HTML = template.HTML(b.String())
	return entry, nil
}

type widgetPage struct {
	adminPage
	Widgets []widget.Widget
	Areas   []widgetAreaOption
	Types   []widgetTypeOption
}

type widgetAreaOption struct {
	Key   string
	Label string
}

type widgetTypeOption struct {
	Key   string
	Label string
}

func (s *Server) handleWidgets(w http.ResponseWriter, r *http.Request) {
	page := widgetPage{
		adminPage: s.adminPage(r, "小工具", "widgets"),
		Areas:     s.widgetAreaOptions(),
		Types:     s.widgetTypeOptions(),
	}
	page.Notice = r.URL.Query().Get("notice")
	items, err := s.widgets.List(r.Context(), false)
	if err != nil {
		s.log.Error("list widgets", "error", err)
	}
	page.Widgets = items
	s.admin.render(w, http.StatusOK, "widgets", page)
}

func (s *Server) widgetAreaOptions() []widgetAreaOption {
	th := s.themes.Current()
	if th == nil || len(th.Manifest.WidgetAreas) == 0 {
		return []widgetAreaOption{{Key: "sidebar", Label: "侧边栏"}}
	}
	options := make([]widgetAreaOption, 0, len(th.Manifest.WidgetAreas))
	for key, label := range th.Manifest.WidgetAreas {
		options = append(options, widgetAreaOption{Key: key, Label: label})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Key < options[j].Key })
	return options
}

func (s *Server) widgetTypeOptions() []widgetTypeOption {
	options := make([]widgetTypeOption, 0, len(widget.Types))
	for _, item := range widget.Types {
		options = append(options, widgetTypeOption{Key: item, Label: widgetLabels[item]})
	}
	return options
}

func (s *Server) handleWidgetCreate(w http.ResponseWriter, r *http.Request) {
	area := strings.TrimSpace(r.FormValue("area"))
	widgetType := strings.TrimSpace(r.FormValue("type"))
	if area == "" || !isWidgetType(widgetType) {
		http.Redirect(w, r, "/admin/widgets?notice="+url.QueryEscape("请选择区域和类型。"), http.StatusSeeOther)
		return
	}
	if _, err := s.widgets.Create(r.Context(), widget.Widget{
		Area: area, Type: widgetType,
		Title:  strings.TrimSpace(r.FormValue("title")),
		Config: strings.TrimSpace(r.FormValue("config")),
	}); err != nil {
		s.log.Error("create widget", "error", err)
		http.Redirect(w, r, "/admin/widgets?notice="+url.QueryEscape("创建失败："+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/widgets?notice="+url.QueryEscape("已添加小工具。"), http.StatusSeeOther)
}

func (s *Server) handleWidgetToggle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.FormValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	enabled := r.FormValue("enabled") != ""
	if err := s.widgets.SetEnabled(r.Context(), uint(id), enabled); err != nil {
		s.log.Error("toggle widget", "error", err)
	}
	http.Redirect(w, r, "/admin/widgets", http.StatusSeeOther)
}

func (s *Server) handleWidgetMove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.FormValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	direction := 1
	if r.FormValue("direction") == "up" {
		direction = -1
	}
	if err := s.widgets.Move(r.Context(), uint(id), direction); err != nil {
		s.log.Error("move widget", "error", err)
	}
	http.Redirect(w, r, "/admin/widgets", http.StatusSeeOther)
}

func (s *Server) handleWidgetUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.FormValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.widgets.Update(r.Context(), uint(id),
		strings.TrimSpace(r.FormValue("title")), strings.TrimSpace(r.FormValue("config"))); err != nil {
		s.log.Error("update widget", "error", err)
	}
	http.Redirect(w, r, "/admin/widgets?notice="+url.QueryEscape("已保存小工具。"), http.StatusSeeOther)
}

func (s *Server) handleWidgetDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.FormValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.widgets.Delete(r.Context(), uint(id)); err != nil {
		s.log.Error("delete widget", "error", err)
	}
	http.Redirect(w, r, "/admin/widgets?notice="+url.QueryEscape("已删除小工具。"), http.StatusSeeOther)
}

func isWidgetType(name string) bool {
	for _, item := range widget.Types {
		if item == name {
			return true
		}
	}
	return false
}
