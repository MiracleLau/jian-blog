package backup

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Restore extracts a backup zip into an empty data directory. It refuses to
// overwrite an existing database unless force is true.
func Restore(zipPath, dataDir string, force bool) error {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开备份: %w", err)
	}
	defer reader.Close()

	hasDB := false
	for _, file := range reader.File {
		name := filepath.ToSlash(file.Name)
		if name == "blog.db" {
			hasDB = true
		}
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			return fmt.Errorf("备份包含不安全路径 %q", file.Name)
		}
	}
	if !hasDB {
		return fmt.Errorf("备份缺少 blog.db")
	}

	target := filepath.Join(dataDir, "blog.db")
	if !force {
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("目标数据库已存在，使用 -force 覆盖")
		}
	}
	// Keep the staging directory on the target filesystem so the final
	// rename does not cross devices.
	tmp, err := os.MkdirTemp(filepath.Dir(filepath.Clean(dataDir)), ".myblog-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := extractZip(&reader.Reader, tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(tmp, "blog.db"), target); err != nil {
		return fmt.Errorf("写入数据库: %w", err)
	}
	if info, err := os.Stat(filepath.Join(tmp, "uploads")); err == nil && info.IsDir() {
		if err := os.RemoveAll(filepath.Join(dataDir, "uploads")); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(tmp, "uploads"), filepath.Join(dataDir, "uploads")); err != nil {
			return fmt.Errorf("写入上传目录: %w", err)
		}
	}
	return nil
}

func extractZip(reader *zip.Reader, target string) error {
	for _, file := range reader.File {
		path := filepath.Join(target, filepath.FromSlash(file.Name))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		src, err := file.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		src.Close()
		if closeErr := dst.Close(); copyErr == nil {
			copyErr = closeErr
		}
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}
