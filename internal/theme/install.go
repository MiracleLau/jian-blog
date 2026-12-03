package theme

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// MaxZipSize is the compressed upload limit.
	MaxZipSize = 20 << 20
	// InstallMaxUnpacked bounds a zip bomb.
	InstallMaxUnpacked = 60 << 20
	installMaxFiles    = 600
	installMaxFile     = 10 << 20
)

// InstallZIP validates a theme package and installs it as themes/<slug>.
// Nothing is replaced unless the whole package validates: the new files are
// staged first, and an existing directory is moved to a backup that is
// restored if the final rename fails.
func (m *Manager) InstallZIP(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxZipSize {
		return "", fmt.Errorf("压缩包必须在 1 字节到 %d MB 之间", MaxZipSize>>20)
	}
	m.installMu.Lock()
	defer m.installMu.Unlock()

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 zip：%w", err)
	}
	files, err := safeZipFiles(reader)
	if err != nil {
		return "", err
	}

	staging, err := os.MkdirTemp(m.themesDir, ".stage-")
	if err != nil {
		return "", fmt.Errorf("创建临时目录：%w", err)
	}
	defer os.RemoveAll(staging)
	root, err := extractZip(files, staging)
	if err != nil {
		return "", err
	}

	manifest, err := readManifest(os.DirFS(root))
	if err != nil {
		return "", fmt.Errorf("压缩包缺少有效的 theme.toml：%w", err)
	}
	slug := manifest.Theme.Slug
	if slug == "" {
		return "", fmt.Errorf("安装包必须在 theme.toml 里声明 theme.slug")
	}
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("theme.slug %q 只能使用小写字母、数字、- 和 _", slug)
	}

	// Load from the staging directory while resolving parents from the real
	// themes directory. This validates the manifest, templates, parent chain
	// and (when enabled) theme.lua before anything is moved.
	if _, err := m.loadRoot(slug, os.DirFS(root)); err != nil {
		return "", fmt.Errorf("主题校验失败：%w", err)
	}

	target := filepath.Join(m.themesDir, slug)
	backup := ""
	if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
		backup = filepath.Join(m.themesDir, fmt.Sprintf(".backup-%s-%d", slug, time.Now().UnixNano()))
		if err := os.Rename(target, backup); err != nil {
			return "", fmt.Errorf("备份旧主题：%w", err)
		}
	}
	if err := os.Rename(root, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return "", fmt.Errorf("安装主题：%w", err)
	}
	return slug, nil
}

// safeZipFiles rejects traversal, symlinks, oversized entries and too many
// files before anything is written to disk.
func safeZipFiles(reader *zip.Reader) ([]*zip.File, error) {
	if len(reader.File) > installMaxFiles {
		return nil, fmt.Errorf("压缩包文件过多（最多 %d 个）", installMaxFiles)
	}
	var files []*zip.File
	var total uint64
	for _, file := range reader.File {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		clean := path.Clean(name)
		if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, ":") {
			return nil, fmt.Errorf("压缩包包含非法路径 %q", file.Name)
		}
		if file.FileInfo().Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("压缩包不能包含符号链接 %q", file.Name)
		}
		if file.FileInfo().IsDir() {
			continue
		}
		if file.UncompressedSize64 > installMaxFile {
			return nil, fmt.Errorf("文件 %q 超过 %d MB", file.Name, installMaxFile>>20)
		}
		total += file.UncompressedSize64
		if total > InstallMaxUnpacked {
			return nil, fmt.Errorf("解压后总大小超过 %d MB", InstallMaxUnpacked>>20)
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("压缩包是空的")
	}
	return files, nil
}

// extractZip writes files into dir and returns the theme root. A zip with a
// single top-level folder is unwrapped, which is how most themes are packed.
func extractZip(files []*zip.File, dir string) (string, error) {
	prefix := commonPrefix(files)
	root := dir
	if prefix != "" {
		root = filepath.Join(dir, prefix)
	}
	for _, file := range files {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		name = path.Clean(name)
		if prefix != "" {
			name = strings.TrimPrefix(name, prefix+"/")
		}
		if name == "" || name == "." {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return "", fmt.Errorf("压缩包路径越界：%q", file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		src, err := file.Open()
		if err != nil {
			return "", err
		}
		dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			src.Close()
			return "", err
		}
		written, copyErr := io.Copy(dst, io.LimitReader(src, installMaxFile+1))
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if written > installMaxFile {
			return "", fmt.Errorf("文件 %q 超过 %d MB", file.Name, installMaxFile>>20)
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	if _, err := os.Stat(filepath.Join(root, "theme.toml")); err != nil {
		return "", fmt.Errorf("压缩包根目录缺少 theme.toml")
	}
	return root, nil
}

// commonPrefix returns the single top-level directory shared by every file,
// or "" when the theme files are already at the archive root.
func commonPrefix(files []*zip.File) string {
	prefix := ""
	for _, file := range files {
		name := strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "./")
		if name == "" || strings.HasPrefix(name, ".") {
			return ""
		}
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		if prefix == "" {
			prefix = parts[0]
		} else if prefix != parts[0] {
			return ""
		}
	}
	if prefix == "" {
		return ""
	}
	return prefix
}

// loadRoot loads slug using root as its own layer and resolves parents from
// the manager's themes directory.
func (m *Manager) loadRoot(slug string, root fs.FS) (*Theme, error) {
	seen := map[string]bool{slug: true}
	layers := []layer{{slug: slug, root: root}}
	manifest, err := readManifest(root)
	if err != nil {
		return nil, err
	}
	current := manifest.Theme.Parent
	for current != "" {
		if seen[current] {
			return nil, fmt.Errorf("theme parent cycle at %q", current)
		}
		seen[current] = true
		parentRoot, err := m.themeRoot(current)
		if err != nil {
			return nil, fmt.Errorf("parent theme %q: %w", current, err)
		}
		parentManifest, err := readManifest(parentRoot)
		if err != nil {
			return nil, fmt.Errorf("theme %q: %w", current, err)
		}
		layers = append(layers, layer{slug: current, root: parentRoot})
		current = parentManifest.Theme.Parent
	}
	if !seen["default"] {
		fallback, err := defaultLayer()
		if err != nil {
			return nil, err
		}
		layers = append(layers, fallback)
	}
	return loadLayers(layers, slug, m.luaEnabled)
}

// BackupAvailable reports whether a previous version of slug is kept.
func (m *Manager) BackupAvailable(slug string) bool {
	entries, err := os.ReadDir(m.themesDir)
	if err != nil {
		return false
	}
	prefix := ".backup-" + slug + "-"
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			return true
		}
	}
	return false
}

// Rollback restores the newest backup for slug. The replaced version is kept
// as another backup, so a rollback can itself be undone.
func (m *Manager) Rollback(slug string) error {
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("invalid theme slug %q", slug)
	}
	m.installMu.Lock()
	defer m.installMu.Unlock()
	entries, err := os.ReadDir(m.themesDir)
	if err != nil {
		return err
	}
	prefix := ".backup-" + slug + "-"
	latest := ""
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			if latest == "" || entry.Name() > latest {
				latest = entry.Name()
			}
		}
	}
	if latest == "" {
		return fmt.Errorf("主题 %q 没有可回滚的备份", slug)
	}
	target := filepath.Join(m.themesDir, slug)
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		aside := filepath.Join(m.themesDir, fmt.Sprintf(".backup-%s-%d", slug, time.Now().UnixNano()))
		if err := os.Rename(target, aside); err != nil {
			return fmt.Errorf("暂存当前版本：%w", err)
		}
	}
	if err := os.Rename(filepath.Join(m.themesDir, latest), target); err != nil {
		return fmt.Errorf("恢复备份：%w", err)
	}
	if current := m.Current(); current != nil && current.Slug == slug {
		if err := m.Reload(); err != nil {
			return fmt.Errorf("已回滚，但重新加载失败：%w", err)
		}
	}
	return nil
}
