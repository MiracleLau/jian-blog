package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"myblog/internal/model"

	"gorm.io/gorm"
)

const CookieName = "blog_session"

type Manager struct {
	db     *gorm.DB
	ttl    time.Duration
	secure bool
}

func NewManager(db *gorm.DB, ttl time.Duration, secure bool) *Manager {
	return &Manager{db: db, ttl: ttl, secure: secure}
}

func (m *Manager) Create(ctx context.Context, w http.ResponseWriter, r *http.Request, user *model.User) error {
	// Drop a previous session for this browser, if any.
	if c, err := r.Cookie(CookieName); err == nil {
		_ = m.db.WithContext(ctx).Where("token_hash = ?", hashToken(c.Value)).Delete(&model.Session{}).Error
	}

	token, err := randomToken(32)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	session := model.Session{
		TokenHash: hashToken(token),
		UserID:    user.ID,
		ExpiresAt: now.Add(m.ttl),
		IP:        ClientIP(r),
		UserAgent: r.UserAgent(),
		CreatedAt: now,
	}
	if err := m.db.WithContext(ctx).Create(&session).Error; err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(m.ttl.Seconds()),
		Expires:  session.ExpiresAt,
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (m *Manager) Lookup(ctx context.Context, r *http.Request) (*model.User, *model.Session, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, nil, false
	}
	var session model.Session
	err = m.db.WithContext(ctx).Where("token_hash = ?", hashToken(c.Value)).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, false
	}
	if err != nil {
		return nil, nil, false
	}
	if time.Now().UTC().After(session.ExpiresAt) {
		_ = m.db.WithContext(ctx).Delete(&session).Error
		return nil, nil, false
	}
	var user model.User
	if err := m.db.WithContext(ctx).Where("id = ?", session.UserID).First(&user).Error; err != nil {
		return nil, nil, false
	}
	return &user, &session, true
}

func (m *Manager) Delete(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		_ = m.db.WithContext(ctx).Where("token_hash = ?", hashToken(c.Value)).Delete(&model.Session{}).Error
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type sessionContextKey struct{}

func WithSession(ctx context.Context, user *model.User, session *model.Session) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, sessionUser{user: user, session: session})
}

type sessionUser struct {
	user    *model.User
	session *model.Session
}

func FromContext(ctx context.Context) (*model.User, *model.Session, bool) {
	v, ok := ctx.Value(sessionContextKey{}).(sessionUser)
	if !ok || v.user == nil {
		return nil, nil, false
	}
	return v.user, v.session, true
}
