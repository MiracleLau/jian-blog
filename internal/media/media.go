package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/jpeg"
	"image/png"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"myblog/internal/model"

	"golang.org/x/image/draw"
	"gorm.io/gorm"
)

const (
	MaxSize        = 10 << 20
	thumbnailWidth = 480
)

var (
	ErrUnsupported = errors.New("unsupported image type")
	ErrTooLarge    = errors.New("image too large")
	ErrNotFound    = errors.New("media not found")
	ErrInUse       = errors.New("media still referenced")
)

type Store struct {
	db  *gorm.DB
	dir string
	now func() time.Time
}

func New(db *gorm.DB, uploadDir string) *Store {
	return &Store{db: db, dir: uploadDir, now: time.Now}
}

// Save validates and stores an image. Identical bytes reuse the existing row.
func (s *Store) Save(ctx context.Context, data []byte, originalName string) (*model.Media, error) {
	if len(data) > MaxSize {
		return nil, ErrTooLarge
	}
	mime := detectImageMIME(data)
	if mime == "" {
		return nil, ErrUnsupported
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 25_000_000 {
		return nil, ErrUnsupported
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif"}[mime]

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if existing, err := s.byHash(ctx, hash); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}

	now := s.now().UTC()
	relDir := filepath.Join(now.Format("2006"), now.Format("01"))
	base := hash[:24] + ext
	relPath := filepath.Join(relDir, base)
	absDir := filepath.Join(s.dir, relDir)
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("create upload dir: %w", err)
	}
	if err := writeFile(filepath.Join(absDir, base), data); err != nil {
		return nil, err
	}

	urlPath := "/uploads/" + filepath.ToSlash(relPath)
	thumbURL := urlPath
	if mime != "image/gif" && cfg.Width > thumbnailWidth {
		thumbName := hash[:24] + "-thumb" + ext
		thumbAbs := filepath.Join(absDir, thumbName)
		if err := s.writeThumb(data, thumbAbs, mime); err != nil {
			// A failed thumbnail must not lose the original upload.
			thumbURL = urlPath
		} else {
			thumbURL = "/uploads/" + filepath.ToSlash(filepath.Join(relDir, thumbName))
		}
	}

	item := &model.Media{
		Path:         urlPath,
		ThumbPath:    thumbURL,
		MIME:         mime,
		Size:         int64(len(data)),
		Width:        cfg.Width,
		Height:       cfg.Height,
		OriginalName: cleanName(originalName),
		Hash:         hash,
		CreatedAt:    now,
	}
	if err := s.db.WithContext(ctx).Create(item).Error; err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Store) byHash(ctx context.Context, hash string) (*model.Media, error) {
	var item model.Media
	err := s.db.WithContext(ctx).Where("hash = ?", hash).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) writeThumb(data []byte, target, mime string) error {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	bounds := img.Bounds()
	height := bounds.Dy() * thumbnailWidth / bounds.Dx()
	if height < 1 {
		height = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, thumbnailWidth, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)

	var buf bytes.Buffer
	switch mime {
	case "image/jpeg":
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
			return err
		}
	default:
		if err := png.Encode(&buf, dst); err != nil {
			return err
		}
	}
	return writeFile(target, buf.Bytes())
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write upload: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("finish upload: %w", err)
	}
	return nil
}

func detectImageMIME(data []byte) string {
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg", "image/png", "image/gif":
		return mime
	default:
		return ""
	}
}

func cleanName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" {
		name = "image"
	}
	runes := []rune(name)
	if len(runes) > 200 {
		name = string(runes[:200])
	}
	return name
}

// ImportFile registers an existing image file without moving it. It is used
// by the Markdown importer, which copies uploads at their original URLs.
func (s *Store) ImportFile(ctx context.Context, absPath, urlPath, originalName string) error {
	urlPath = strings.TrimSpace(urlPath)
	if !strings.HasPrefix(urlPath, "/uploads/") || strings.Contains(urlPath, "..") {
		return fmt.Errorf("invalid upload path %q", urlPath)
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.Media{}).
		Where("path = ?", urlPath).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	if len(data) > MaxSize {
		return ErrTooLarge
	}
	mime := detectImageMIME(data)
	if mime == "" {
		return ErrUnsupported
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 25_000_000 {
		return ErrUnsupported
	}
	rel := strings.TrimPrefix(filepath.ToSlash(urlPath), "/uploads/")
	target := filepath.Join(s.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := writeFile(target, data); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	item := &model.Media{
		Path: urlPath, ThumbPath: urlPath, MIME: mime,
		Size: int64(len(data)), Width: cfg.Width, Height: cfg.Height,
		OriginalName: cleanName(originalName), Hash: hex.EncodeToString(sum[:]),
		CreatedAt: s.now().UTC(),
	}
	return s.db.WithContext(ctx).Create(item).Error
}

// List returns one page of media, newest first, with the total count.
func (s *Store) List(ctx context.Context, page, perPage int) ([]model.Media, int64, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 200 {
		perPage = 40
	}
	var total int64
	if err := s.db.WithContext(ctx).Model(&model.Media{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.Media
	err := s.db.WithContext(ctx).Order("created_at DESC, id DESC").
		Offset((page - 1) * perPage).Limit(perPage).Find(&items).Error
	return items, total, err
}

// InUse reports whether an uploaded URL is referenced by content, theme
// options or a widget. Deleting such a file would break a page.
func (s *Store) InUse(ctx context.Context, path string) (bool, error) {
	type count struct{ Value int64 }
	var found count
	err := s.db.WithContext(ctx).Raw(`
		SELECT
			(SELECT count(*) FROM contents
			 WHERE deleted_at IS NULL AND (
				cover = ? OR html LIKE ? OR markdown LIKE ? OR meta_json LIKE ?
			 )) +
			(SELECT count(*) FROM theme_options WHERE value = ?) +
			(SELECT count(*) FROM widgets WHERE config LIKE ?) +
			(SELECT count(*) FROM revisions WHERE markdown LIKE ? OR html LIKE ?) AS value`,
		path, "%"+path+"%", "%"+path+"%", "%"+path+"%", path, "%"+path+"%",
		"%"+path+"%", "%"+path+"%").
		Scan(&found).Error
	if err != nil {
		return false, err
	}
	return found.Value > 0, nil
}

// Delete removes a media row and its files. It refuses URLs still in use.
func (s *Store) Delete(ctx context.Context, id uint) error {
	var item model.Media
	if err := s.db.WithContext(ctx).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	used, err := s.InUse(ctx, item.Path)
	if err != nil {
		return err
	}
	if used {
		return ErrInUse
	}
	if err := s.db.WithContext(ctx).Delete(&model.Media{}, id).Error; err != nil {
		return err
	}
	s.removeUpload(item.Path)
	if item.ThumbPath != "" && item.ThumbPath != item.Path {
		s.removeUpload(item.ThumbPath)
	}
	return nil
}

// Orphans lists media rows that nothing references: no content, theme option
// or widget points at their URL. One scan of all references, not one per file.
func (s *Store) Orphans(ctx context.Context) ([]model.Media, error) {
	var items []model.Media
	if err := s.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&items).Error; err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	rows, err := s.db.WithContext(ctx).Raw(`
		SELECT cover FROM contents WHERE deleted_at IS NULL AND cover <> ''
		UNION ALL SELECT html FROM contents WHERE deleted_at IS NULL AND html <> ''
		UNION ALL SELECT markdown FROM contents WHERE deleted_at IS NULL AND markdown <> ''
		UNION ALL SELECT meta_json FROM contents WHERE deleted_at IS NULL AND meta_json <> ''
		UNION ALL SELECT value FROM theme_options
		UNION ALL SELECT config FROM widgets
		UNION ALL SELECT markdown FROM revisions WHERE markdown <> ''
		UNION ALL SELECT html FROM revisions WHERE html <> ''`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs strings.Builder
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs.WriteString(ref)
		refs.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	haystack := refs.String()
	orphans := make([]model.Media, 0, len(items))
	for _, item := range items {
		if !strings.Contains(haystack, item.Path) {
			orphans = append(orphans, item)
		}
	}
	return orphans, nil
}

// DeleteOrphans removes every unreferenced media row and its files.
func (s *Store) DeleteOrphans(ctx context.Context) (int, error) {
	orphans, err := s.Orphans(ctx)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, item := range orphans {
		switch err := s.Delete(ctx, item.ID); {
		case err == nil:
			deleted++
		case errors.Is(err, ErrNotFound), errors.Is(err, ErrInUse):
			// Referenced or already gone between the scan and the delete.
		default:
			return deleted, err
		}
	}
	return deleted, nil
}

func (s *Store) removeUpload(urlPath string) {
	if !strings.HasPrefix(urlPath, "/uploads/") || strings.Contains(urlPath, "..") {
		return
	}
	_ = os.Remove(filepath.Join(s.dir, filepath.FromSlash(strings.TrimPrefix(urlPath, "/uploads/"))))
}
