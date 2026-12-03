package backup

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gorm.io/gorm"
)

// Create writes a zip containing a consistent database snapshot and the
// uploads directory. The caller should stop writes (or the server) first.
func Create(ctx context.Context, gdb *gorm.DB, dataDir, outPath string) error {
	tmp := filepath.Join(dataDir, "backup-snapshot.db")
	_ = os.Remove(tmp)
	defer os.Remove(tmp)

	quoted := "'" + strings.ReplaceAll(filepath.ToSlash(tmp), "'", "''") + "'"
	if err := gdb.WithContext(ctx).Exec("VACUUM INTO " + quoted).Error; err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}

	file, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)

	if err := addFile(writer, "blog.db", tmp); err != nil {
		_ = writer.Close()
		_ = file.Close()
		_ = os.Remove(outPath)
		return err
	}

	uploads := filepath.Join(dataDir, "uploads")
	err = filepath.Walk(uploads, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		return addFile(writer, filepath.ToSlash(relative), path)
	})
	if err != nil && !os.IsNotExist(err) {
		_ = writer.Close()
		_ = file.Close()
		_ = os.Remove(outPath)
		return err
	}

	if err := writer.Close(); err != nil {
		_ = file.Close()
		_ = os.Remove(outPath)
		return err
	}
	return file.Close()
}

func addFile(writer *zip.Writer, name, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = name
	header.Method = zip.Deflate
	dst, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}
