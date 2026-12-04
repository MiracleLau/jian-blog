package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"myblog/internal/model"
)

var (
	firstImagePattern = regexp.MustCompile(`(?is)<img\b[^>]*?\ssrc\s*=\s*["']([^"']+)["']`)
	coverSeedPattern  = regexp.MustCompile(`^[a-f0-9]{16}$`)
)

// coverFor picks the article cover: explicit cover, then the first image in
// the rendered body, then a deterministic generated SVG.
func coverFor(item *model.Content) string {
	if cover := strings.TrimSpace(item.Cover); cover != "" {
		return cover
	}
	if image := firstImageURL(item.HTML); image != "" {
		return image
	}
	return generatedCoverPath(item.Path)
}

func firstImageURL(markup string) string {
	for _, match := range firstImagePattern.FindAllStringSubmatch(markup, -1) {
		source := strings.TrimSpace(html.UnescapeString(match[1]))
		if source == "" {
			continue
		}
		parsed, err := url.Parse(source)
		if err != nil {
			continue
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https":
			return source
		case "":
			if strings.HasPrefix(source, "/") {
				return source
			}
		}
	}
	return ""
}

func generatedCoverPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "/covers/" + hex.EncodeToString(sum[:8])
}

func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
	seed := r.PathValue("seed")
	if !coverSeedPattern.MatchString(seed) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(coverSVG(seed))
}

// coverSVG draws a small deterministic gradient from the seed. The same
// article always gets the same image, so caches and lists stay stable.
func coverSVG(seed string) []byte {
	raw, _ := hex.DecodeString(seed)
	hue := int(raw[0]) * 360 / 255
	hue2 := (hue + 35 + int(raw[1])%70) % 360
	cx := 180 + int(raw[2])*3
	cy := 120 + int(raw[3])*2
	r := 120 + int(raw[4])%120
	cx2 := 760 + int(raw[5])*2
	cy2 := 300 + int(raw[6])%220
	r2 := 80 + int(raw[7])%100
	line := 120 + int(raw[7])%260
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(%d 45%% 82%%)"/><stop offset="1" stop-color="hsl(%d 55%% 52%%)"/></linearGradient></defs><rect width="1200" height="630" fill="url(#g)"/><circle cx="%d" cy="%d" r="%d" fill="#fff" opacity=".12"/><circle cx="%d" cy="%d" r="%d" fill="#fff" opacity=".10"/><path d="M0 %d L1200 %d" stroke="#fff" stroke-opacity=".14" stroke-width="2"/></svg>`,
		hue, hue2, cx, cy, r, cx2, cy2, r2, line, line+180))
}
