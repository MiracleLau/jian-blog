package theme_test

import (
	"archive/zip"
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"myblog/internal/theme"
)

func themeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func manager(t *testing.T) (*theme.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := theme.NewManager(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return m, dir
}

const demoManifest = `[theme]
name = "Demo"
slug = "demo"
version = "1.0.0"
`

func TestInstallZIPAndActivate(t *testing.T) {
	m, dir := manager(t)
	data := themeZip(t, map[string]string{
		"demo/theme.toml":          demoManifest,
		"demo/templates/home.html": `<html><body>installed {{.SiteTitle}}</body></html>`,
	})
	slug, err := m.InstallZIP(data)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if slug != "demo" {
		t.Errorf("slug = %q", slug)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo", "theme.toml")); err != nil {
		t.Fatalf("installed files: %v", err)
	}
	if err := m.Activate("demo"); err != nil {
		t.Fatalf("activate: %v", err)
	}
	body, err := m.Current().Render("home", map[string]any{"SiteTitle": "站点"})
	if err != nil || !strings.Contains(string(body), "installed 站点") {
		t.Fatalf("render = %q, %v", body, err)
	}
}

func TestInstallZIPRejectsBadPackagesAndKeepsExisting(t *testing.T) {
	m, _ := manager(t)
	good := themeZip(t, map[string]string{
		"demo/theme.toml":          demoManifest,
		"demo/templates/home.html": `good`,
	})
	if _, err := m.InstallZIP(good); err != nil {
		t.Fatalf("first install: %v", err)
	}

	bad := []map[string]string{
		{"demo/templates/home.html": `missing manifest`},
		{"demo/theme.toml": demoManifest, "demo/templates/home.html": `{{if}}`},
		{"../evil": "x"},
		{"demo/theme.toml": strings.Replace(demoManifest, `slug = "demo"`, `slug = "Bad Slug"`, 1)},
	}
	for i, files := range bad {
		if _, err := m.InstallZIP(themeZip(t, files)); err == nil {
			t.Errorf("package %d was accepted", i)
		}
	}
	th, err := m.Load("demo")
	if err != nil {
		t.Fatalf("existing theme broken: %v", err)
	}
	body, _ := th.Render("home", nil)
	if !strings.Contains(string(body), "good") {
		t.Error("failed install replaced the existing theme")
	}
}

func TestInstallZIPNeedsParent(t *testing.T) {
	m, _ := manager(t)
	data := themeZip(t, map[string]string{
		"theme.toml": `[theme]
name = "Child"
slug = "child"
version = "1.0.0"
parent = "missing-parent"
`,
		"templates/home.html": `child`,
	})
	if _, err := m.InstallZIP(data); err == nil {
		t.Fatal("child theme without parent was accepted")
	}
}

func TestInstallZIPAgainReplaces(t *testing.T) {
	m, dir := manager(t)
	v1 := themeZip(t, map[string]string{
		"demo/theme.toml":          demoManifest,
		"demo/templates/home.html": `v1`,
	})
	if _, err := m.InstallZIP(v1); err != nil {
		t.Fatal(err)
	}
	v2 := themeZip(t, map[string]string{
		"demo/theme.toml":          demoManifest,
		"demo/templates/home.html": `v2`,
	})
	if _, err := m.InstallZIP(v2); err != nil {
		t.Fatal(err)
	}
	body, err := m.Load("demo")
	if err != nil {
		t.Fatal(err)
	}
	out, _ := body.Render("home", nil)
	if string(out) != "v2" {
		t.Errorf("render = %q, want v2", out)
	}
	entries, _ := os.ReadDir(dir)
	foundBackup := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".backup-demo-") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Error("previous version was not kept as a backup")
	}

	if !m.BackupAvailable("demo") {
		t.Fatal("backup not reported")
	}
	if err := m.Rollback("demo"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	restored, err := m.Load("demo")
	if err != nil {
		t.Fatal(err)
	}
	out, _ = restored.Render("home", nil)
	if string(out) != "v1" {
		t.Errorf("after rollback = %q, want v1", out)
	}
}
