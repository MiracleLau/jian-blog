package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"myblog/internal/auth"
	"myblog/internal/model"
	"myblog/internal/testutil"
)

func TestSessionLifecycle(t *testing.T) {
	gdb := testutil.DB(t)
	user := model.User{Username: "admin", PasswordHash: "x"}
	if err := gdb.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	manager := auth.NewManager(gdb, time.Hour, false)

	createReq := httptest.NewRequest("POST", "/admin/login", nil)
	createReq.RemoteAddr = "192.0.2.10:1234"
	createRec := httptest.NewRecorder()
	if err := manager.Create(createReq.Context(), createRec, createReq, &user); err != nil {
		t.Fatalf("create session: %v", err)
	}
	cookies := createRec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != auth.CookieName || cookie.Value == "" {
		t.Fatalf("unexpected cookie: %+v", cookie)
	}
	if !cookie.HttpOnly {
		t.Error("session cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("unexpected SameSite: %v", cookie.SameSite)
	}

	var stored model.Session
	if err := gdb.First(&stored).Error; err != nil {
		t.Fatalf("read session: %v", err)
	}
	if stored.TokenHash == cookie.Value {
		t.Error("token stored in plain text")
	}

	lookupReq := httptest.NewRequest("GET", "/admin/", nil)
	lookupReq.AddCookie(cookie)
	gotUser, gotSession, ok := manager.Lookup(lookupReq.Context(), lookupReq)
	if !ok || gotUser.ID != user.ID || gotSession.ID != stored.ID {
		t.Fatal("valid session not found")
	}

	// Expired sessions are rejected and removed.
	if err := gdb.Model(&model.Session{}).Where("id = ?", stored.ID).
		Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("expire session: %v", err)
	}
	if _, _, ok := manager.Lookup(lookupReq.Context(), lookupReq); ok {
		t.Fatal("expired session accepted")
	}

	// A fresh session can be deleted.
	createRec2 := httptest.NewRecorder()
	if err := manager.Create(createReq.Context(), createRec2, createReq, &user); err != nil {
		t.Fatalf("create second session: %v", err)
	}
	cookie2 := createRec2.Result().Cookies()[0]
	deleteReq := httptest.NewRequest("POST", "/admin/logout", nil)
	deleteReq.AddCookie(cookie2)
	deleteRec := httptest.NewRecorder()
	manager.Delete(deleteReq.Context(), deleteRec, deleteReq)
	if _, _, ok := manager.Lookup(deleteReq.Context(), deleteReq); ok {
		t.Fatal("deleted session still valid")
	}
}

func TestSecureCookie(t *testing.T) {
	gdb := testutil.DB(t)
	user := model.User{Username: "admin", PasswordHash: "x"}
	if err := gdb.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	manager := auth.NewManager(gdb, time.Hour, true)
	req := httptest.NewRequest("POST", "/admin/login", nil)
	rec := httptest.NewRecorder()
	if err := manager.Create(req.Context(), rec, req, &user); err != nil {
		t.Fatalf("create session: %v", err)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.Secure {
		t.Error("secure manager produced an insecure cookie")
	}
}
