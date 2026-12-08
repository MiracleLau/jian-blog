package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"myblog/internal/menu"
)

type menuRow struct {
	Title string
	URL   string
	Depth int
}

type menuLink struct {
	Title string
	URL   string
}

type menuPage struct {
	adminPage
	Primary    []menuRow
	Footer     []menuRow
	Pages      []menuLink
	Categories []menuLink
}

func (s *Server) handleMenus(w http.ResponseWriter, r *http.Request) {
	page := menuPage{adminPage: s.adminPage(r, "菜单", "menus")}
	primary, err := s.menus.Tree(r.Context(), "primary")
	if err != nil {
		s.log.Error("list primary menu", "error", err)
	}
	page.Primary = menuRows(primary)
	footer, err := s.menus.Tree(r.Context(), "footer")
	if err != nil {
		s.log.Error("list footer menu", "error", err)
	}
	page.Footer = menuRows(footer)
	pages, err := s.content.PublishedPages(r.Context())
	if err != nil {
		s.log.Error("list pages for menu", "error", err)
	}
	for _, item := range pages {
		page.Pages = append(page.Pages, menuLink{Title: item.Title, URL: item.Path})
	}
	categories, err := s.content.CategoryTree(r.Context())
	if err != nil {
		s.log.Error("list categories for menu", "error", err)
	}
	for _, category := range categories {
		page.Categories = append(page.Categories, menuLink{
			Title: category.Name, URL: "/category/" + category.Slug,
		})
	}
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "menus", page)
}

func (s *Server) handleMenusSave(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无法读取表单", http.StatusBadRequest)
		return
	}
	primary, primaryErr := menuInputs(r, "primary")
	footer, footerErr := menuInputs(r, "footer")
	if primaryErr != nil || footerErr != nil {
		page := menuPage{
			adminPage: s.adminPage(r, "菜单", "menus"),
			Primary:   menuFormRows(r, "primary"),
			Footer:    menuFormRows(r, "footer"),
		}
		if primaryErr != nil {
			page.Error = primaryErr.Error()
		} else {
			page.Error = footerErr.Error()
		}
		s.admin.render(w, http.StatusBadRequest, "menus", page)
		return
	}
	if err := s.menus.Save(r.Context(), "primary", "主导航", primary); err != nil {
		s.renderMenuError(w, r, err)
		return
	}
	if err := s.menus.Save(r.Context(), "footer", "页脚", footer); err != nil {
		s.renderMenuError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/menus?notice=已保存。", http.StatusSeeOther)
}

func (s *Server) renderMenuError(w http.ResponseWriter, r *http.Request, err error) {
	page := menuPage{
		adminPage: s.adminPage(r, "菜单", "menus"),
		Primary:   menuFormRows(r, "primary"),
		Footer:    menuFormRows(r, "footer"),
	}
	page.Error = err.Error()
	s.admin.render(w, http.StatusBadRequest, "menus", page)
}

func menuRows(items []menu.Item) []menuRow {
	var rows []menuRow
	var walk func([]menu.Item, int)
	walk = func(list []menu.Item, depth int) {
		for _, item := range list {
			rows = append(rows, menuRow{Title: item.Title, URL: item.URL, Depth: depth})
			walk(item.Children, depth+1)
		}
	}
	walk(items, 0)
	return rows
}

func menuFormRows(r *http.Request, key string) []menuRow {
	titles := r.Form[key+"_title"]
	urls := r.Form[key+"_url"]
	depths := r.Form[key+"_depth"]
	rows := make([]menuRow, 0, len(titles))
	for i, title := range titles {
		row := menuRow{Title: title}
		if i < len(urls) {
			row.URL = urls[i]
		}
		if i < len(depths) {
			row.Depth, _ = strconv.Atoi(depths[i])
		}
		rows = append(rows, row)
	}
	return rows
}

func menuInputs(r *http.Request, key string) ([]menu.Input, error) {
	titles := r.Form[key+"_title"]
	urls := r.Form[key+"_url"]
	depths := r.Form[key+"_depth"]
	if len(titles) != len(urls) || len(urls) != len(depths) {
		return nil, fmt.Errorf("菜单数据不完整，请刷新后重试")
	}
	inputs := make([]menu.Input, 0, len(titles))
	for i, rawTitle := range titles {
		title := strings.TrimSpace(rawTitle)
		target := strings.TrimSpace(urls[i])
		if title == "" && target == "" {
			continue
		}
		if title == "" || target == "" {
			return nil, fmt.Errorf("菜单项「%s」需要同时填写标题和链接", firstNonEmpty(title, target))
		}
		depth, _ := strconv.Atoi(depths[i])
		inputs = append(inputs, menu.Input{Title: title, URL: target, Depth: depth})
	}
	return inputs, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return "未命名"
}
