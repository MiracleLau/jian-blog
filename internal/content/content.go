package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"myblog/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultPerPage = 10
	maxPerPage     = 100
)

type Store struct {
	db  *gorm.DB
	now func() time.Time
}

func New(db *gorm.DB) *Store {
	return &Store{db: db, now: time.Now}
}

// NewWithClock is used by tests that need deterministic scheduling.
func NewWithClock(db *gorm.DB, now func() time.Time) *Store {
	return &Store{db: db, now: now}
}

type Input struct {
	Kind     string
	Title    string
	Path     string
	Format   string
	Markdown string
	HTML     string
	Text     string
	TOCJSON  string
	Summary  string
	Cover    string
	Status   string

	Visibility   string
	PasswordHash string

	PublishedAt *time.Time
	Pinned      bool
	CategoryID  *uint
	SetCategory bool // update should apply CategoryID even when nil
	Template    string
	SetTemplate bool // update should apply Template even when empty
	MetaJSON    string
	AuthorID    uint
	TagIDs      []uint
	Version     int64 // UpdatedAt.UnixNano seen by the editor; 0 skips the check
}

type ListFilter struct {
	Kind          string
	Status        string
	CategoryID    *uint
	CategoryIDs   []uint
	TagID         *uint
	Query         string
	PublishedOnly bool
	PinnedFirst   bool
	Page          int
	PerPage       int
}

type ListResult struct {
	Items   []model.Content
	Total   int64
	Page    int
	PerPage int
}

func (s *Store) Create(ctx context.Context, in Input) (*model.Content, error) {
	now := s.now().UTC()
	item, err := s.build(in, now)
	if err != nil {
		return nil, err
	}
	item.CreatedAt = now
	item.UpdatedAt = now

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkPathAvailable(tx, item.Path, 0); err != nil {
			return err
		}
		if err := tx.Create(item).Error; err != nil {
			return mapWriteError(err)
		}
		return replaceTags(tx, item.ID, in.TagIDs)
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Store) Update(ctx context.Context, id uint, in Input) (*model.Content, error) {
	now := s.now().UTC()

	var item *model.Content
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.Content
		if err := tx.First(&existing, id).Error; err != nil {
			return notFound(err)
		}
		if in.Version != 0 && existing.UpdatedAt.UnixNano() != in.Version {
			return ErrConflict
		}
		updated, err := s.apply(existing, in, now)
		if err != nil {
			return err
		}
		if updated.Path != existing.Path {
			if err := checkPathAvailable(tx, updated.Path, id); err != nil {
				return err
			}
			if wasPublic(existing) {
				if err := writeRedirect(tx, existing.Path, updated.Path, now); err != nil {
					return err
				}
			}
		}
		if err := tx.Save(&updated).Error; err != nil {
			return mapWriteError(err)
		}
		if in.TagIDs != nil {
			if err := replaceTags(tx, updated.ID, in.TagIDs); err != nil {
				return err
			}
		}
		item = &updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Store) Delete(ctx context.Context, id uint) error {
	res := s.db.WithContext(ctx).Delete(&model.Content{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Get(ctx context.Context, id uint) (*model.Content, error) {
	var item model.Content
	if err := s.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, notFound(err)
	}
	return &item, nil
}

// GetByPath returns an active content row regardless of publish status.
func (s *Store) GetByPath(ctx context.Context, path string) (*model.Content, error) {
	var item model.Content
	if err := s.db.WithContext(ctx).Where("path = ?", path).First(&item).Error; err != nil {
		return nil, notFound(err)
	}
	return &item, nil
}

// PublishedByPath returns content published at this moment, including
// password and private items. Callers enforce their access rules.
func (s *Store) PublishedByPath(ctx context.Context, path string) (*model.Content, error) {
	now := s.now().UTC()
	var item model.Content
	err := s.db.WithContext(ctx).Where("path = ?", path).Where(visibleClause, now, now).
		First(&item).Error
	if err != nil {
		return nil, notFound(err)
	}
	return &item, nil
}

func (s *Store) RedirectFor(ctx context.Context, fromPath string) (*model.Redirect, error) {
	normalized, err := NormalizePath(fromPath)
	if err != nil {
		return nil, err
	}
	var redirect model.Redirect
	if err := s.db.WithContext(ctx).Where("from_path = ?", normalized).First(&redirect).Error; err != nil {
		return nil, notFound(err)
	}
	return &redirect, nil
}

func (s *Store) List(ctx context.Context, filter ListFilter) (ListResult, error) {
	now := s.now().UTC()
	page := filter.Page
	if page < 1 {
		page = 1
	}
	perPage := filter.PerPage
	if perPage <= 0 {
		perPage = defaultPerPage
	}
	if perPage > maxPerPage {
		perPage = maxPerPage
	}

	query := s.filtered(filter, now)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return ListResult{}, err
	}

	order := "COALESCE(published_at, created_at) DESC, id DESC"
	if filter.PinnedFirst {
		order = "pinned DESC, " + order
	}
	var items []model.Content
	if err := s.filtered(filter, now).
		Order(order).
		Offset((page - 1) * perPage).
		Limit(perPage).
		Find(&items).Error; err != nil {
		return ListResult{}, err
	}
	return ListResult{Items: items, Total: total, Page: page, PerPage: perPage}, nil
}

// PublishedPages lists published pages (title and path) for the menu editor's
// quick-add picker. Only published pages have a reachable URL.
func (s *Store) PublishedPages(ctx context.Context) ([]model.Content, error) {
	var items []model.Content
	err := s.db.WithContext(ctx).
		Select("title", "path").
		Where("kind = ? AND status = ?", model.KindPage, model.StatusPublished).
		Order("title").
		Find(&items).Error
	return items, err
}

func (s *Store) filtered(filter ListFilter, now time.Time) *gorm.DB {
	query := s.db.Model(&model.Content{})
	if filter.Kind != "" {
		query = query.Where("kind = ?", filter.Kind)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if len(filter.CategoryIDs) > 0 {
		query = query.Where("category_id IN ?", filter.CategoryIDs)
	} else if filter.CategoryID != nil {
		query = query.Where("category_id = ?", *filter.CategoryID)
	}
	if filter.TagID != nil {
		sub := s.db.Model(&model.ContentTag{}).Select("content_id").Where("tag_id = ?", *filter.TagID)
		query = query.Where("id IN (?)", sub)
	}
	if filter.Query != "" {
		like := "%" + filter.Query + "%"
		query = query.Where("(title LIKE ? OR text LIKE ?)", like, like)
	}
	if filter.PublishedOnly {
		query = query.Where(visibleClause, now, now).
			Where("(visibility = ? OR visibility = '')", model.VisibilityPublic)
	}
	return query
}

const visibleClause = `((status = 'published' AND (published_at IS NULL OR published_at <= ?)) ` +
	`OR (status = 'scheduled' AND published_at IS NOT NULL AND published_at <= ?))`

func (s *Store) build(in Input, now time.Time) (*model.Content, error) {
	path, err := resolvePath(in.Path, in.Title)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: 标题不能为空", ErrInvalidInput)
	}
	if len([]rune(title)) > 200 {
		return nil, fmt.Errorf("%w: 标题不能超过 200 个字符", ErrInvalidInput)
	}
	if in.Kind != model.KindPost && in.Kind != model.KindPage {
		return nil, fmt.Errorf("%w: 未知内容类型 %q", ErrInvalidInput, in.Kind)
	}
	if in.Format != model.FormatMarkdown && !(in.Format == model.FormatHTML && in.Kind == model.KindPage) {
		return nil, fmt.Errorf("%w: 未知内容格式 %q", ErrInvalidInput, in.Format)
	}
	if in.AuthorID == 0 {
		return nil, fmt.Errorf("%w: 缺少作者", ErrInvalidInput)
	}

	item := &model.Content{
		Kind:         in.Kind,
		Title:        title,
		Path:         path,
		Format:       in.Format,
		Markdown:     in.Markdown,
		HTML:         in.HTML,
		Text:         in.Text,
		TOCJSON:      in.TOCJSON,
		Summary:      in.Summary,
		Cover:        in.Cover,
		Status:       in.Status,
		Visibility:   normalizeVisibility(in.Visibility),
		PasswordHash: in.PasswordHash,
		Pinned:       in.Pinned,
		CategoryID:   in.CategoryID,
		Template:     in.Template,
		MetaJSON:     in.MetaJSON,
		AuthorID:     in.AuthorID,
	}
	if item.Status == "" {
		item.Status = model.StatusDraft
	}
	if item.Visibility != model.VisibilityPassword {
		item.PasswordHash = ""
	} else if item.PasswordHash == "" {
		return nil, fmt.Errorf("%w: 密码文章需要设置密码", ErrInvalidInput)
	}
	if err := applyPublish(item, in, now); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Store) apply(existing model.Content, in Input, now time.Time) (model.Content, error) {
	path, err := resolvePath(in.Path, in.Title)
	if err != nil {
		return model.Content{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return model.Content{}, fmt.Errorf("%w: 标题不能为空", ErrInvalidInput)
	}
	if len([]rune(title)) > 200 {
		return model.Content{}, fmt.Errorf("%w: 标题不能超过 200 个字符", ErrInvalidInput)
	}
	if in.Format != model.FormatMarkdown && !(in.Format == model.FormatHTML && existing.Kind == model.KindPage) {
		return model.Content{}, fmt.Errorf("%w: 未知内容格式 %q", ErrInvalidInput, in.Format)
	}

	updated := existing
	updated.Title = title
	updated.Path = path
	updated.Format = in.Format
	updated.Markdown = in.Markdown
	updated.HTML = in.HTML
	updated.Text = in.Text
	updated.TOCJSON = in.TOCJSON
	updated.Summary = in.Summary
	updated.Cover = in.Cover
	updated.Status = in.Status
	if in.Visibility != "" {
		updated.Visibility = normalizeVisibility(in.Visibility)
	} else {
		updated.Visibility = normalizeVisibility(updated.Visibility)
	}
	if updated.Visibility == model.VisibilityPassword {
		if in.PasswordHash != "" {
			updated.PasswordHash = in.PasswordHash
		}
		if updated.PasswordHash == "" {
			return model.Content{}, fmt.Errorf("%w: 密码文章需要设置密码", ErrInvalidInput)
		}
	} else {
		updated.PasswordHash = ""
	}
	updated.Pinned = in.Pinned
	if in.SetCategory || in.CategoryID != nil {
		updated.CategoryID = in.CategoryID
	}
	if in.SetTemplate || in.Template != "" {
		updated.Template = in.Template
	}
	if in.MetaJSON != "" {
		updated.MetaJSON = in.MetaJSON
	}
	updated.UpdatedAt = now
	if updated.Status == "" {
		updated.Status = model.StatusDraft
	}
	if err := applyPublish(&updated, in, now); err != nil {
		return model.Content{}, err
	}
	return updated, nil
}

func normalizeVisibility(value string) string {
	switch value {
	case model.VisibilityPassword, model.VisibilityPrivate:
		return value
	default:
		return model.VisibilityPublic
	}
}

func applyPublish(item *model.Content, in Input, now time.Time) error {
	if in.PublishedAt != nil {
		value := in.PublishedAt.UTC()
		item.PublishedAt = &value
	}
	switch item.Status {
	case model.StatusDraft:
		return nil
	case model.StatusPublished:
		if item.PublishedAt == nil {
			value := now
			item.PublishedAt = &value
		}
		return nil
	case model.StatusScheduled:
		if item.PublishedAt == nil || !item.PublishedAt.After(now) {
			return fmt.Errorf("%w: 定时文章需要未来的发布时间", ErrInvalidInput)
		}
		return nil
	default:
		return fmt.Errorf("%w: 未知状态 %q", ErrInvalidInput, item.Status)
	}
}

func resolvePath(raw, title string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		slug := NormalizeSlug(title)
		if slug == "" {
			return "", fmt.Errorf("%w: 无法从标题生成路径", ErrInvalidPath)
		}
		raw = "/" + slug
	}
	return NormalizePath(raw)
}

func checkPathAvailable(tx *gorm.DB, path string, excludeID uint) error {
	var count int64
	query := tx.Model(&model.Content{}).Where("path = ?", path)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%w: %s", ErrPathInUse, path)
	}
	if err := tx.Model(&model.Redirect{}).Where("from_path = ?", path).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%w: %s", ErrPathInUse, path)
	}
	return nil
}

func replaceTags(tx *gorm.DB, contentID uint, tagIDs []uint) error {
	if err := tx.Where("content_id = ?", contentID).Delete(&model.ContentTag{}).Error; err != nil {
		return err
	}
	seen := make(map[uint]bool, len(tagIDs))
	links := make([]model.ContentTag, 0, len(tagIDs))
	for _, id := range tagIDs {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		links = append(links, model.ContentTag{ContentID: contentID, TagID: id})
	}
	if len(links) == 0 {
		return nil
	}
	return tx.Create(&links).Error
}

// writeRedirect points oldPath at newPath and flattens chains that ended at
// oldPath so readers take one hop.
func writeRedirect(tx *gorm.DB, oldPath, newPath string, now time.Time) error {
	if err := tx.Model(&model.Redirect{}).
		Where("to_path = ? AND from_path <> ?", oldPath, newPath).
		Update("to_path", newPath).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "from_path"}},
		DoUpdates: clause.AssignmentColumns([]string{"to_path", "code"}),
	}).Create(&model.Redirect{
		FromPath:  oldPath,
		ToPath:    newPath,
		Code:      301,
		CreatedAt: now,
	}).Error
}

func wasPublic(item model.Content) bool {
	return item.Status != model.StatusDraft || item.PublishedAt != nil
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func mapWriteError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") {
		return fmt.Errorf("%w: %s", ErrPathInUse, msg)
	}
	return err
}
