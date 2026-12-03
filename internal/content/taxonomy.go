package content

import (
	"context"
	"fmt"
	"strings"

	"myblog/internal/model"

	"gorm.io/gorm"
)

// ResolveCategory returns the category id for a name, creating it when new.
// An empty name clears the category.
func (s *Store) ResolveCategory(ctx context.Context, name string) (*uint, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	slug := NormalizeSlug(name)
	if slug == "" {
		return nil, fmt.Errorf("%w: 分类名称无效", ErrInvalidInput)
	}
	var category model.Category
	err := s.db.WithContext(ctx).Where("slug = ?", slug).First(&category).Error
	if err == nil {
		return &category.ID, nil
	}
	if err != gorm.ErrRecordNotFound {
		return nil, err
	}
	category = model.Category{Name: name, Slug: slug}
	if err := s.db.WithContext(ctx).Create(&category).Error; err != nil {
		// A concurrent writer may have created the same slug first.
		if findErr := s.db.WithContext(ctx).Where("slug = ?", slug).First(&category).Error; findErr != nil {
			return nil, err
		}
	}
	return &category.ID, nil
}

// ResolveTags returns ids for tag names, creating missing tags in order.
func (s *Store) ResolveTags(ctx context.Context, names []string) ([]uint, error) {
	ids := make([]uint, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		slug := NormalizeSlug(name)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		var tag model.Tag
		err := s.db.WithContext(ctx).Where("slug = ?", slug).First(&tag).Error
		if err == gorm.ErrRecordNotFound {
			tag = model.Tag{Name: name, Slug: slug}
			if createErr := s.db.WithContext(ctx).Create(&tag).Error; createErr != nil {
				if findErr := s.db.WithContext(ctx).Where("slug = ?", slug).First(&tag).Error; findErr != nil {
					return nil, createErr
				}
			}
		} else if err != nil {
			return nil, err
		}
		ids = append(ids, tag.ID)
	}
	return ids, nil
}

// TagsFor lists the tags attached to one content row.
func (s *Store) TagsFor(ctx context.Context, contentID uint) ([]model.Tag, error) {
	var tags []model.Tag
	err := s.db.WithContext(ctx).
		Joins("JOIN content_tags ON content_tags.tag_id = tags.id").
		Where("content_tags.content_id = ?", contentID).
		Order("tags.name").
		Find(&tags).Error
	return tags, err
}

func (s *Store) CategoryBySlug(ctx context.Context, slug string) (*model.Category, error) {
	var category model.Category
	if err := s.db.WithContext(ctx).Where("slug = ?", slug).First(&category).Error; err != nil {
		return nil, notFound(err)
	}
	return &category, nil
}

// CategoryByID loads one category by primary key.
func (s *Store) CategoryByID(ctx context.Context, id uint) (*model.Category, error) {
	var category model.Category
	if err := s.db.WithContext(ctx).First(&category, id).Error; err != nil {
		return nil, notFound(err)
	}
	return &category, nil
}

func (s *Store) TagBySlug(ctx context.Context, slug string) (*model.Tag, error) {
	var tag model.Tag
	if err := s.db.WithContext(ctx).Where("slug = ?", slug).First(&tag).Error; err != nil {
		return nil, notFound(err)
	}
	return &tag, nil
}

// Categories lists categories with published post counts for widgets.
func (s *Store) Categories(ctx context.Context) ([]model.Category, error) {
	var items []model.Category
	err := s.db.WithContext(ctx).Order("name").Find(&items).Error
	return items, err
}

// Tags lists tags with published post counts for widgets.
func (s *Store) Tags(ctx context.Context) ([]model.Tag, error) {
	var items []model.Tag
	err := s.db.WithContext(ctx).Order("name").Find(&items).Error
	return items, err
}
