package web

import (
	"net/http"
	"net/url"
	"strings"

	"myblog/internal/auth"

	"gorm.io/gorm"
)

type settingsPage struct {
	adminPage
	SiteTitle       string
	SiteSubtitle    string
	SiteDescription string
	TOTPEnabled     bool
	TOTPSetupSecret string
	TOTPSetupURI    string
}

func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	page := s.buildSettingsPage(r)
	page.Notice = r.URL.Query().Get("notice")
	s.admin.render(w, http.StatusOK, "settings", page)
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.FormValue("site_title"))
	subtitle := strings.TrimSpace(r.FormValue("site_subtitle"))
	description := strings.TrimSpace(r.FormValue("site_description"))
	if title == "" {
		title = "我的博客"
	}
	if len([]rune(title)) > 60 {
		s.renderSettingsError(w, r, title, subtitle, description, "站点名称不能超过 60 个字符。")
		return
	}
	if len([]rune(subtitle)) > 200 {
		s.renderSettingsError(w, r, title, subtitle, description, "站点副标题不能超过 200 个字符。")
		return
	}
	if len([]rune(description)) > 200 {
		s.renderSettingsError(w, r, title, subtitle, description, "站点描述不能超过 200 个字符。")
		return
	}
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := s.settings.SetTx(r.Context(), tx, "site_title", title); err != nil {
			return err
		}
		if err := s.settings.SetTx(r.Context(), tx, "site_subtitle", subtitle); err != nil {
			return err
		}
		return s.settings.SetTx(r.Context(), tx, "site_description", description)
	})
	if err != nil {
		s.log.Error("save settings", "error", err)
		s.renderSettingsError(w, r, title, subtitle, description, "保存失败，请重试。")
		return
	}
	http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("设置已保存。"), http.StatusSeeOther)
}

func (s *Server) buildSettingsPage(r *http.Request) settingsPage {
	page := settingsPage{adminPage: s.adminPage(r, "设置", "settings")}
	var err error
	if page.SiteTitle, err = s.settings.Get(r.Context(), "site_title", "我的博客"); err != nil {
		s.log.Error("read site title", "error", err)
	}
	if page.SiteSubtitle, err = s.settings.Get(r.Context(), "site_subtitle", defaultSiteSubtitle); err != nil {
		s.log.Error("read site subtitle", "error", err)
	}
	if page.SiteDescription, err = s.settings.Get(r.Context(), "site_description", ""); err != nil {
		s.log.Error("read site description", "error", err)
	}
	if user, _, ok := auth.FromContext(r.Context()); ok && user.TOTPSecret != "" {
		page.TOTPEnabled = true
	} else if pending, err := s.settings.Get(r.Context(), totpPendingSetting, ""); err == nil && pending != "" {
		page.TOTPSetupSecret = pending
		account := "admin"
		if user, _, ok := auth.FromContext(r.Context()); ok {
			account = user.Username
		}
		page.TOTPSetupURI = auth.TOTPURI(totpIssuer, account, pending)
	}
	return page
}

func (s *Server) renderSettingsError(w http.ResponseWriter, r *http.Request, title, subtitle, description, message string) {
	page := s.buildSettingsPage(r)
	page.SiteTitle = title
	page.SiteSubtitle = subtitle
	page.SiteDescription = description
	page.Error = message
	s.admin.render(w, http.StatusBadRequest, "settings", page)
}
