package content

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrNotFound     = errors.New("content not found")
	ErrInvalidPath  = errors.New("invalid path")
	ErrReservedPath = errors.New("reserved path")
	ErrPathInUse    = errors.New("path already in use")
	ErrInvalidInput = errors.New("invalid content")
	ErrConflict     = errors.New("content changed elsewhere")
)

// reservedPrefixes cannot be the first segment of a content path.
var reservedPrefixes = map[string]bool{
	"admin": true, "api": true, "assets": true, "uploads": true,
	"theme-assets": true, "preview": true, "search": true, "tags": true,
	"tag": true, "category": true, "archive": true, "page": true,
	"feed.xml": true, "sitemap.xml": true, "robots.txt": true, "healthz": true,
	"covers": true,
}

// NormalizeSlug lowercases and keeps letters, digits, dashes and underscores.
// Other punctuation and whitespace become a single dash.
func NormalizeSlug(raw string) string {
	s := strings.ToLower(norm.NFC.String(strings.TrimSpace(raw)))
	var b strings.Builder
	separator := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
			separator = false
		case r == '-' || r == '.':
			if b.Len() > 0 && !separator {
				b.WriteRune(r)
				separator = true
			}
		default:
			if b.Len() > 0 && !separator {
				b.WriteByte('-')
				separator = true
			}
		}
	}
	return strings.Trim(b.String(), "-_.")
}

// NormalizePath cleans a user-supplied content path. Chinese segments are
// preserved; every segment is normalized like a slug.
func NormalizePath(raw string) (string, error) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return "", fmt.Errorf("%w: 路径不能为空", ErrInvalidPath)
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	segments := make([]string, 0, 4)
	for _, part := range strings.Split(raw, "/") {
		switch part {
		case "", ".", " ":
			continue
		case "..":
			return "", fmt.Errorf("%w: 路径不能包含 ..", ErrInvalidPath)
		}
		segment := NormalizeSlug(part)
		if segment == "" {
			return "", fmt.Errorf("%w: 路径段无效", ErrInvalidPath)
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return "", fmt.Errorf("%w: 不能使用根路径", ErrInvalidPath)
	}
	if reservedPrefixes[segments[0]] {
		return "", fmt.Errorf("%w: /%s", ErrReservedPath, segments[0])
	}
	return "/" + strings.Join(segments, "/"), nil
}
