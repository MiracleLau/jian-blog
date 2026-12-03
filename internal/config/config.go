package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Config is loaded from BLOG_* environment variables.
type Config struct {
	Addr       string
	DataDir    string
	ThemesDir  string
	BaseURL    string
	Env        string
	Secret     string
	SessionTTL time.Duration
	LogLevel   slog.Level
	LuaEnabled bool
}

func Load() (Config, error) {
	dataDir := filepath.Clean(envOr("BLOG_DATA_DIR", "data"))
	themesDir := filepath.Clean(envOr("BLOG_THEMES_DIR", "themes"))
	if err := ensureDirs(dataDir, themesDir); err != nil {
		return Config{}, err
	}

	baseURL := strings.TrimRight(envOr("BLOG_BASE_URL", "http://localhost:8917"), "/")
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("BLOG_BASE_URL must be an absolute http(s) URL, got %q", baseURL)
	}

	secret := strings.TrimSpace(os.Getenv("BLOG_SECRET"))
	if secret == "" {
		secret, err = loadOrCreateSecret(dataDir)
		if err != nil {
			return Config{}, err
		}
	}

	ttl := 30 * 24 * time.Hour
	if raw := strings.TrimSpace(os.Getenv("BLOG_SESSION_TTL")); raw != "" {
		ttl, err = time.ParseDuration(raw)
		if err != nil || ttl <= 0 {
			return Config{}, fmt.Errorf("BLOG_SESSION_TTL must be a positive duration, got %q", raw)
		}
	}

	return Config{
		Addr:       envOr("BLOG_ADDR", "127.0.0.1:8917"),
		DataDir:    dataDir,
		ThemesDir:  themesDir,
		BaseURL:    baseURL,
		Env:        strings.ToLower(envOr("BLOG_ENV", "dev")),
		Secret:     secret,
		SessionTTL: ttl,
		LogLevel:   parseLogLevel(envOr("BLOG_LOG_LEVEL", "info")),
		LuaEnabled: envBool("BLOG_LUA_ENABLED", false),
	}, nil
}

func (c Config) IsProduction() bool { return c.Env == "production" }

func (c Config) SecureCookies() bool {
	u, err := url.Parse(c.BaseURL)
	return err == nil && u.Scheme == "https"
}

func ensureDirs(dataDir, themesDir string) error {
	for _, dir := range []string{
		dataDir,
		filepath.Join(dataDir, "uploads"),
		filepath.Join(dataDir, "backups"),
		themesDir,
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return fmt.Errorf("chmod %s: %w", dataDir, err)
	}
	return nil
}

func loadOrCreateSecret(dataDir string) (string, error) {
	path := filepath.Join(dataDir, "secret")
	if b, err := os.ReadFile(path); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read secret: %w", err)
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	secret := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write secret: %w", err)
	}
	return secret, nil
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
