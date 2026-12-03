package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"myblog/internal/theme"
)

type themeOptionField struct {
	Key         string
	Label       string
	Description string
	Type        string
	Value       string
	Checked     bool
	Choices     []theme.Choice
	Min         *float64
	Max         *float64
}

type themePage struct {
	adminPage
	Current    theme.Info
	Themes     []theme.Info
	Options    []themeOptionField
	Previewing string
	LuaEnabled bool
}

func (s *Server) handleThemePage(w http.ResponseWriter, r *http.Request) {
	page, err := s.buildThemePage(r)
	if err != nil {
		s.log.Error("theme page", "error", err)
		http.Error(w, "无法读取主题", http.StatusInternalServerError)
		return
	}
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "theme", page)
}

func (s *Server) buildThemePage(r *http.Request) (themePage, error) {
	current := s.themes.Current()
	if current == nil {
		return themePage{}, fmt.Errorf("no active theme")
	}
	page := themePage{
		adminPage: s.adminPage(r, "主题", "theme"),
		Current: theme.Info{
			Slug:        current.Slug,
			Name:        current.Manifest.Theme.Name,
			Version:     current.Manifest.Theme.Version,
			Author:      current.Manifest.Theme.Author,
			Description: current.Manifest.Theme.Description,
			Parent:      current.Manifest.Theme.Parent,
			Active:      true,
		},
		Themes:     s.themes.List(),
		LuaEnabled: s.cfg.LuaEnabled,
	}
	if slug, ok := s.previewSlug(r); ok {
		page.Previewing = slug
	}
	values := map[string]any{}
	if len(current.Manifest.Options) > 0 && s.options != nil {
		var err error
		values, err = s.options.Values(r.Context(), current.Slug, current.Manifest.Options)
		if err != nil {
			return themePage{}, err
		}
	}
	for key, def := range current.Manifest.Options {
		field := themeOptionField{
			Key: key, Label: def.Label, Description: def.Description,
			Type: def.Type, Choices: def.Choices, Min: def.Min, Max: def.Max,
		}
		switch value := values[key].(type) {
		case bool:
			field.Checked = value
		case float64:
			field.Value = strconv.FormatFloat(value, 'f', -1, 64)
		case string:
			field.Value = value
		}
		page.Options = append(page.Options, field)
	}
	return page, nil
}

func (s *Server) handleThemeActivate(w http.ResponseWriter, r *http.Request) {
	slug := r.FormValue("slug")
	if err := s.themes.Activate(slug); err != nil {
		s.log.Warn("activate theme", "error", err, "slug", slug)
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("启用失败："+err.Error()), http.StatusSeeOther)
		return
	}
	if err := s.settings.Set(r.Context(), "active_theme", slug); err != nil {
		s.log.Error("save active theme", "error", err)
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("主题已启用，但未能保存设置。"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("已启用主题。"), http.StatusSeeOther)
}

func (s *Server) handleThemeInstall(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, theme.MaxZipSize+(1<<20))
	if err := r.ParseMultipartForm(theme.MaxZipSize + (1 << 20)); err != nil {
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("无法读取压缩包：文件过大或格式错误。"), http.StatusSeeOther)
		return
	}
	file, header, err := r.FormFile("theme_zip")
	if err != nil {
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("请选择一个 zip 主题包。"), http.StatusSeeOther)
		return
	}
	defer file.Close()
	if header.Size > theme.MaxZipSize {
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape(fmt.Sprintf("压缩包不能超过 %d MB。", theme.MaxZipSize>>20)), http.StatusSeeOther)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, theme.MaxZipSize+1))
	if err != nil || len(data) > theme.MaxZipSize {
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("读取压缩包失败。"), http.StatusSeeOther)
		return
	}
	slug, err := s.themes.InstallZIP(data)
	if err != nil {
		s.log.Warn("install theme", "error", err)
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("安装失败："+err.Error()), http.StatusSeeOther)
		return
	}
	s.previewMu.Lock()
	delete(s.previewThemes, slug)
	s.previewMu.Unlock()
	notice := "已安装主题 " + slug + "，可在列表中启用。"
	if current := s.themes.Current(); current != nil && current.Slug == slug {
		// Reinstalling the active theme needs a reload so templates and the
		// asset filesystem point at the same version.
		if err := s.themes.Reload(); err != nil {
			notice = "已安装主题 " + slug + "，但重新加载失败：" + err.Error()
		} else {
			notice = "已安装并重新加载主题 " + slug + "。"
		}
	}
	http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func (s *Server) handleThemeRollback(w http.ResponseWriter, r *http.Request) {
	slug := r.FormValue("slug")
	if err := s.themes.Rollback(slug); err != nil {
		s.log.Warn("rollback theme", "error", err, "slug", slug)
		http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("回滚失败："+err.Error()), http.StatusSeeOther)
		return
	}
	s.previewMu.Lock()
	delete(s.previewThemes, slug)
	s.previewMu.Unlock()
	http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("已回滚到上一版本。"), http.StatusSeeOther)
}

func (s *Server) handleThemeOptions(w http.ResponseWriter, r *http.Request) {
	current := s.themes.Current()
	if current == nil {
		http.Error(w, "主题不可用", http.StatusInternalServerError)
		return
	}
	if _, err := s.options.Save(r.Context(), current.Slug, current.Manifest.Options, r.Form); err != nil {
		page, pageErr := s.buildThemePage(r)
		if pageErr != nil {
			http.Error(w, "无法读取主题", http.StatusInternalServerError)
			return
		}
		page.Error = err.Error()
		s.admin.render(w, http.StatusBadRequest, "theme", page)
		return
	}
	http.Redirect(w, r, "/admin/theme?notice="+url.QueryEscape("主题选项已保存。"), http.StatusSeeOther)
}
