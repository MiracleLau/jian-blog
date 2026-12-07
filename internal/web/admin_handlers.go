package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"myblog/internal/auth"
	"myblog/internal/model"
	"myblog/internal/version"

	"gorm.io/gorm"
)

func (s *Server) adminPage(r *http.Request, title, active string) adminPage {
	user, _, _ := auth.FromContext(r.Context())
	return adminPage{
		Title:        title,
		Active:       active,
		User:         user,
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
	}
}

func (s *Server) handleSetupGet(w http.ResponseWriter, r *http.Request) {
	if s.setupDone(r.Context()) {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	s.admin.render(w, http.StatusOK, "setup", adminPage{
		Title:        "安装",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
	})
}

func (s *Server) handleSetupPost(w http.ResponseWriter, r *http.Request) {
	if s.setupDone(r.Context()) {
		http.Error(w, "安装已完成，请直接登录。", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderSetup(w, r, http.StatusBadRequest, "表单无法解析。")
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	confirm := r.FormValue("password_confirm")
	siteTitle := strings.TrimSpace(r.FormValue("site_title"))

	if err := auth.ValidateUsername(username); err != nil {
		s.renderSetup(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidatePassword(password); err != nil {
		s.renderSetup(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if password != confirm {
		s.renderSetup(w, r, http.StatusBadRequest, "两次输入的密码不一致。")
		return
	}
	if siteTitle == "" {
		siteTitle = "我的博客"
	}
	if len([]rune(siteTitle)) > 60 {
		s.renderSetup(w, r, http.StatusBadRequest, "站点名称不能超过 60 个字符。")
		return
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		s.log.Error("hash password", "error", err)
		s.renderSetup(w, r, http.StatusInternalServerError, "创建失败，请重试。")
		return
	}

	now := time.Now().UTC()
	user := model.User{
		Username:     username,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		if err := s.settings.SetTx(r.Context(), tx, "site_title", siteTitle); err != nil {
			return err
		}
		return s.settings.SetTx(r.Context(), tx, "setup_completed", "1")
	})
	if err != nil {
		s.log.Error("create administrator", "error", err)
		s.renderSetup(w, r, http.StatusInternalServerError, "创建失败，请检查数据目录权限。")
		return
	}

	if err := s.sessions.Create(r.Context(), w, r, &user); err != nil {
		s.log.Error("create session after setup", "error", err)
	}
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (s *Server) renderSetup(w http.ResponseWriter, r *http.Request, status int, message string) {
	s.admin.render(w, status, "setup", adminPage{
		Title:        "安装",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
		Error:        message,
	})
}

func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	s.admin.render(w, http.StatusOK, "login", adminPage{
		Title:        "登录",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
		Next:         safeNext(r.URL.Query().Get("next")),
	})
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "/admin/", "表单无法解析。")
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	next := safeNext(r.FormValue("next"))

	key := auth.LimitKey(r, username)
	if !s.limiter.Allowed(key) {
		s.renderLogin(w, r, http.StatusTooManyRequests, next, "尝试次数过多，请 15 分钟后再试。")
		return
	}

	var user model.User
	err := s.db.WithContext(r.Context()).
		Where("username = ? COLLATE NOCASE", username).
		First(&user).Error
	if err != nil || !auth.VerifyPassword(password, user.PasswordHash) {
		s.limiter.Fail(key)
		s.log.Warn("login failed", "username", username, "remote", r.RemoteAddr)
		s.renderLogin(w, r, http.StatusUnauthorized, next, "用户名或密码不正确。")
		return
	}

	s.limiter.Reset(key)
	if user.TOTPSecret != "" {
		s.setTOTPPending(w, &user)
		http.Redirect(w, r, "/admin/login/totp?next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	if err := s.sessions.Create(r.Context(), w, r, &user); err != nil {
		s.log.Error("create session", "error", err)
		s.renderLogin(w, r, http.StatusInternalServerError, next, "登录失败，请重试。")
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, next, message string) {
	s.admin.render(w, status, "login", adminPage{
		Title:        "登录",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
		Next:         next,
		Error:        message,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.sessions.Delete(r.Context(), w, r)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	page := s.adminPage(r, "仪表盘", "dashboard")
	page.SiteTitle = s.siteTitle(r)
	page.SiteSubtitle = s.siteSubtitle(r)
	page.Notice = strings.TrimSpace(r.URL.Query().Get("notice"))
	if th := s.themes.Current(); th != nil {
		page.ThemeName = th.Manifest.Theme.Name
		page.ThemeVersion = th.Manifest.Theme.Version
	}
	s.admin.render(w, http.StatusOK, "dashboard", page)
}

func (s *Server) handleThemeReload(w http.ResponseWriter, r *http.Request) {
	if err := s.themes.Reload(); err != nil {
		s.log.Error("reload theme", "error", err)
		http.Redirect(w, r, "/admin/?notice="+url.QueryEscape("主题重载失败："+err.Error()), http.StatusSeeOther)
		return
	}
	s.previewMu.Lock()
	s.previewThemes = nil
	s.previewMu.Unlock()
	http.Redirect(w, r, "/admin/?notice="+url.QueryEscape("主题已重新解析。"), http.StatusSeeOther)
}

func (s *Server) handleAdminCatchAll(w http.ResponseWriter, r *http.Request) {
	page := s.adminPage(r, "页面不存在", "notfound")
	s.admin.render(w, http.StatusNotFound, "notfound", page)
}
