package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const previewTTL = time.Hour

func (s *Server) previewSignature(id uint, expires int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	fmt.Fprintf(mac, "%d:%d", id, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

// previewURL is a shareable link that needs no login and stops working after
// an hour.
func (s *Server) previewURL(id uint) string {
	expires := time.Now().Add(previewTTL).Unix()
	return fmt.Sprintf("/preview/%d?expires=%d&sig=%s", id, expires, s.previewSignature(id, expires))
}

func (s *Server) handleSignedPreview(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	expires, err := strconv.ParseInt(r.URL.Query().Get("expires"), 10, 64)
	if err != nil || time.Now().Unix() > expires {
		http.Error(w, "预览链接已过期", http.StatusForbidden)
		return
	}
	expected := s.previewSignature(id, expires)
	if !hmac.Equal([]byte(r.URL.Query().Get("sig")), []byte(expected)) {
		http.Error(w, "预览链接无效", http.StatusForbidden)
		return
	}
	item, err := s.content.Get(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
	s.renderContent(w, r, item, true)
}
