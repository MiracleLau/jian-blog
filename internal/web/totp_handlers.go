package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"myblog/internal/auth"
	"myblog/internal/model"
	"myblog/internal/version"
)

const (
	totpPendingCookie  = "blog_totp_pending"
	totpPendingTTL     = 5 * time.Minute
	totpPendingSetting = "totp_pending"
	totpIssuer         = "myblog"
)

// setTOTPPending marks a password-verified login awaiting its TOTP code.
// The cookie is short-lived and signed, so no extra table is needed.
func (s *Server) setTOTPPending(w http.ResponseWriter, user *model.User) {
	payload := fmt.Sprintf("%d:%d", user.ID, time.Now().Add(totpPendingTTL).Unix())
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	mac.Write([]byte(payload))
	value := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	http.SetCookie(w, &http.Cookie{
		Name:     totpPendingCookie,
		Value:    value,
		Path:     "/admin",
		MaxAge:   int(totpPendingTTL.Seconds()),
		Expires:  time.Now().Add(totpPendingTTL),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearTOTPPending(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     totpPendingCookie,
		Value:    "",
		Path:     "/admin",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) totpPendingUser(r *http.Request) (*model.User, bool) {
	cookie, err := r.Cookie(totpPendingCookie)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	encoded, signature, ok := strings.Cut(cookie.Value, ".")
	if !ok {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	got, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return nil, false
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return nil, false
	}
	idPart, expPart, ok := strings.Cut(string(payload), ":")
	if !ok {
		return nil, false
	}
	id, err := strconv.ParseUint(idPart, 10, 64)
	if err != nil {
		return nil, false
	}
	expires, err := strconv.ParseInt(expPart, 10, 64)
	if err != nil || time.Now().After(time.Unix(expires, 0)) {
		return nil, false
	}
	var user model.User
	if err := s.db.WithContext(r.Context()).First(&user, id).Error; err != nil {
		return nil, false
	}
	return &user, true
}

func (s *Server) handleTOTPGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.totpPendingUser(r); !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	s.admin.render(w, http.StatusOK, "login", adminPage{
		Title:        "两步验证",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
		TOTP:         true,
		Next:         safeNext(r.URL.Query().Get("next")),
	})
}

func (s *Server) handleTOTPPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderTOTP(w, r, http.StatusBadRequest, "/admin/", "表单无法解析。")
		return
	}
	user, ok := s.totpPendingUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	next := safeNext(r.FormValue("next"))
	key := auth.LimitKey(r, user.Username) + "|totp"
	if !s.limiter.Allowed(key) {
		s.renderTOTP(w, r, http.StatusTooManyRequests, next, "尝试次数过多，请 15 分钟后再试。")
		return
	}
	if !auth.VerifyTOTP(user.TOTPSecret, r.FormValue("code"), time.Now()) {
		s.limiter.Fail(key)
		s.log.Warn("totp failed", "username", user.Username, "remote", r.RemoteAddr)
		s.renderTOTP(w, r, http.StatusUnauthorized, next, "验证码不正确。")
		return
	}
	s.limiter.Reset(key)
	s.clearTOTPPending(w)
	if err := s.sessions.Create(r.Context(), w, r, user); err != nil {
		s.log.Error("create session after totp", "error", err)
		s.renderTOTP(w, r, http.StatusInternalServerError, next, "登录失败，请重试。")
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) renderTOTP(w http.ResponseWriter, r *http.Request, status int, next, message string) {
	s.admin.render(w, status, "login", adminPage{
		Title:        "两步验证",
		CSRF:         csrfToken(r),
		BuildVersion: version.Version,
		TOTP:         true,
		Next:         next,
		Error:        message,
	})
}

func (s *Server) handleTOTPStart(w http.ResponseWriter, r *http.Request) {
	if user, _, ok := auth.FromContext(r.Context()); ok && user.TOTPSecret != "" {
		http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("两步验证已经启用。"), http.StatusSeeOther)
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		s.log.Error("generate totp secret", "error", err)
		s.renderSettingsError(w, r, "", "", "", "无法生成密钥，请重试。")
		return
	}
	if err := s.settings.Set(r.Context(), totpPendingSetting, secret); err != nil {
		s.log.Error("save pending totp", "error", err)
		s.renderSettingsError(w, r, "", "", "", "保存失败，请重试。")
		return
	}
	http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("请输入验证器中的验证码完成启用。"), http.StatusSeeOther)
}

func (s *Server) handleTOTPCancel(w http.ResponseWriter, r *http.Request) {
	s.deleteTOTPPending(r)
	http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("已取消启用两步验证。"), http.StatusSeeOther)
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	user, _, ok := auth.FromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	pending, err := s.settings.Get(r.Context(), totpPendingSetting, "")
	if err != nil || pending == "" {
		s.renderSettingsError(w, r, "", "", "", "启用已过期，请重新开始。")
		return
	}
	if !auth.VerifyTOTP(pending, r.FormValue("code"), time.Now()) {
		s.renderSettingsError(w, r, "", "", "", "验证码不正确，请检查验证器后重试。")
		return
	}
	if err := s.db.WithContext(r.Context()).Model(user).Update("totp_secret", pending).Error; err != nil {
		s.log.Error("enable totp", "error", err)
		s.renderSettingsError(w, r, "", "", "", "保存失败，请重试。")
		return
	}
	s.deleteTOTPPending(r)
	http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("两步验证已启用。"), http.StatusSeeOther)
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	user, _, ok := auth.FromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	if !auth.VerifyPassword(r.FormValue("password"), user.PasswordHash) {
		s.renderSettingsError(w, r, "", "", "", "密码不正确，未关闭两步验证。")
		return
	}
	if err := s.db.WithContext(r.Context()).Model(user).Update("totp_secret", "").Error; err != nil {
		s.log.Error("disable totp", "error", err)
		s.renderSettingsError(w, r, "", "", "", "保存失败，请重试。")
		return
	}
	s.deleteTOTPPending(r)
	http.Redirect(w, r, "/admin/settings?notice="+url.QueryEscape("两步验证已关闭。"), http.StatusSeeOther)
}

func (s *Server) deleteTOTPPending(r *http.Request) {
	if err := s.db.WithContext(r.Context()).Where("key = ?", totpPendingSetting).Delete(&model.Setting{}).Error; err != nil {
		s.log.Error("delete pending totp", "error", err)
	}
}
