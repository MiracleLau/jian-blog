package web

import (
	"fmt"
	"net/http"
	"strings"

	"myblog/internal/menu"
)

type menuPage struct {
	adminPage
	PrimaryText string
	FooterText  string
}

func (s *Server) handleMenus(w http.ResponseWriter, r *http.Request) {
	page := menuPage{adminPage: s.adminPage(r, "菜单", "menus")}
	primary, err := s.menus.Tree(r.Context(), "primary")
	if err != nil {
		s.log.Error("list primary menu", "error", err)
	}
	page.PrimaryText = menuToText(primary, 0)
	footer, err := s.menus.Tree(r.Context(), "footer")
	if err != nil {
		s.log.Error("list footer menu", "error", err)
	}
	page.FooterText = menuToText(footer, 0)
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "menus", page)
}

func (s *Server) handleMenusSave(w http.ResponseWriter, r *http.Request) {
	primary, primaryErr := parseMenuText(r.FormValue("primary"))
	footer, footerErr := parseMenuText(r.FormValue("footer"))
	if primaryErr != nil || footerErr != nil {
		page := menuPage{adminPage: s.adminPage(r, "菜单", "menus")}
		page.PrimaryText = r.FormValue("primary")
		page.FooterText = r.FormValue("footer")
		for _, err := range []error{primaryErr, footerErr} {
			if err != nil {
				page.Error = err.Error()
				break
			}
		}
		s.admin.render(w, http.StatusBadRequest, "menus", page)
		return
	}
	if err := s.menus.Save(r.Context(), "primary", "主导航", primary); err != nil {
		page := menuPage{adminPage: s.adminPage(r, "菜单", "menus"), PrimaryText: r.FormValue("primary"), FooterText: r.FormValue("footer")}
		page.Error = err.Error()
		s.admin.render(w, http.StatusBadRequest, "menus", page)
		return
	}
	if err := s.menus.Save(r.Context(), "footer", "页脚", footer); err != nil {
		page := menuPage{adminPage: s.adminPage(r, "菜单", "menus"), PrimaryText: r.FormValue("primary"), FooterText: r.FormValue("footer")}
		page.Error = err.Error()
		s.admin.render(w, http.StatusBadRequest, "menus", page)
		return
	}
	http.Redirect(w, r, "/admin/menus?notice=已保存。", http.StatusSeeOther)
}

func menuToText(items []menu.Item, depth int) string {
	lines := make([]string, 0, len(items))
	indent := strings.Repeat("  ", depth)
	for _, item := range items {
		lines = append(lines, indent+item.Title+" | "+item.URL)
		if len(item.Children) > 0 {
			lines = append(lines, menuToText(item.Children, depth+1))
		}
	}
	return strings.Join(lines, "\n")
}

func parseMenuText(raw string) ([]menu.Input, error) {
	inputs := make([]menu.Input, 0, 8)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.ReplaceAll(line, "\t", "  ")
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" {
			continue
		}
		depth := (len(line) - len(trimmed)) / 2
		title, target, ok := strings.Cut(trimmed, "|")
		if !ok {
			return nil, fmt.Errorf("菜单行「%s」需要写成 标题 | 链接", trimmed)
		}
		inputs = append(inputs, menu.Input{
			Title: strings.TrimSpace(title), URL: strings.TrimSpace(target), Depth: depth,
		})
	}
	return inputs, nil
}
