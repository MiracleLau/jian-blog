package content

import (
	"context"
	"fmt"
	"strings"

	"myblog/internal/model"

	"gorm.io/gorm"
)

// CategoryNode is one category plus its depth in the tree and its post count.
type CategoryNode struct {
	model.Category
	Depth     int
	PostCount int64
}

// CategoryInput is the admin form for creating or updating a category.
type CategoryInput struct {
	Name        string
	Slug        string
	Description string
	ParentID    *uint
}

// CategoryTree lists categories depth-first, with post counts.
func (s *Store) CategoryTree(ctx context.Context) ([]CategoryNode, error) {
	var rows []model.Category
	if err := s.db.WithContext(ctx).Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	counts := map[uint]int64{}
	type total struct {
		CategoryID uint
		Count      int64
	}
	var totals []total
	if err := s.db.WithContext(ctx).Model(&model.Content{}).
		Select("category_id, count(*) AS count").
		Where("kind = ? AND category_id IS NOT NULL", model.KindPost).
		Group("category_id").Scan(&totals).Error; err != nil {
		return nil, err
	}
	for _, row := range totals {
		counts[row.CategoryID] = row.Count
	}

	children := map[uint][]model.Category{}
	var roots []model.Category
	ids := map[uint]bool{}
	for _, row := range rows {
		ids[row.ID] = true
	}
	for _, row := range rows {
		if row.ParentID != nil && ids[*row.ParentID] {
			children[*row.ParentID] = append(children[*row.ParentID], row)
		} else {
			roots = append(roots, row)
		}
	}
	var out []CategoryNode
	var walk func(rows []model.Category, depth int)
	walk = func(rows []model.Category, depth int) {
		for _, row := range rows {
			out = append(out, CategoryNode{Category: row, Depth: depth, PostCount: counts[row.ID]})
			walk(children[row.ID], depth+1)
		}
	}
	walk(roots, 0)
	return out, nil
}

// CreateCategory validates input and creates a category.
func (s *Store) CreateCategory(ctx context.Context, in CategoryInput) (*model.Category, error) {
	name, slug, description, err := s.validateCategory(ctx, in, 0)
	if err != nil {
		return nil, err
	}
	category := model.Category{
		Name: name, Slug: slug, Description: description, ParentID: in.ParentID,
	}
	if err := s.db.WithContext(ctx).Create(&category).Error; err != nil {
		return nil, fmt.Errorf("%w: 分类保存失败", ErrInvalidInput)
	}
	return &category, nil
}

// UpdateCategory validates input and updates an existing category. It refuses
// to move a category under itself or one of its descendants.
func (s *Store) UpdateCategory(ctx context.Context, id uint, in CategoryInput) (*model.Category, error) {
	var category model.Category
	if err := s.db.WithContext(ctx).First(&category, id).Error; err != nil {
		return nil, notFound(err)
	}
	name, slug, description, err := s.validateCategory(ctx, in, id)
	if err != nil {
		return nil, err
	}
	if in.ParentID != nil {
		if *in.ParentID == id {
			return nil, fmt.Errorf("%w: 分类不能作为自己的父分类", ErrInvalidInput)
		}
		descendants, err := s.CategoryDescendants(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, candidate := range descendants {
			if candidate == *in.ParentID {
				return nil, fmt.Errorf("%w: 分类不能移动到自己的子分类下", ErrInvalidInput)
			}
		}
	}
	category.Name = name
	category.Slug = slug
	category.Description = description
	category.ParentID = in.ParentID
	if err := s.db.WithContext(ctx).Save(&category).Error; err != nil {
		return nil, fmt.Errorf("%w: 分类保存失败", ErrInvalidInput)
	}
	return &category, nil
}

// DeleteCategory removes a category, moving its posts and child categories to
// its parent (or the top level).
func (s *Store) DeleteCategory(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var category model.Category
		if err := tx.First(&category, id).Error; err != nil {
			return notFound(err)
		}
		if err := tx.Model(&model.Content{}).Where("category_id = ?", id).
			Update("category_id", category.ParentID).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.Category{}).Where("parent_id = ?", id).
			Update("parent_id", category.ParentID).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Category{}, id).Error
	})
}

// CategoryDescendants returns id and every category below it.
func (s *Store) CategoryDescendants(ctx context.Context, id uint) ([]uint, error) {
	var rows []model.Category
	if err := s.db.WithContext(ctx).Select("id", "parent_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	children := map[uint][]uint{}
	for _, row := range rows {
		if row.ParentID != nil {
			children[*row.ParentID] = append(children[*row.ParentID], row.ID)
		}
	}
	seen := map[uint]bool{id: true}
	queue := []uint{id}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			if !seen[child] {
				seen[child] = true
				queue = append(queue, child)
			}
		}
	}
	ids := make([]uint, 0, len(seen))
	for candidate := range seen {
		ids = append(ids, candidate)
	}
	return ids, nil
}

func (s *Store) validateCategory(ctx context.Context, in CategoryInput, excludeID uint) (string, string, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", "", "", fmt.Errorf("%w: 分类名称不能为空", ErrInvalidInput)
	}
	if len([]rune(name)) > 80 {
		return "", "", "", fmt.Errorf("%w: 分类名称不能超过 80 个字符", ErrInvalidInput)
	}
	slug := NormalizeSlug(strings.TrimSpace(in.Slug))
	if slug == "" {
		slug = NormalizeSlug(name)
	}
	if slug == "" {
		return "", "", "", fmt.Errorf("%w: 分类别名无效", ErrInvalidInput)
	}
	description := strings.TrimSpace(in.Description)
	if len([]rune(description)) > 500 {
		return "", "", "", fmt.Errorf("%w: 分类描述不能超过 500 个字符", ErrInvalidInput)
	}
	if in.ParentID != nil {
		var parent model.Category
		if err := s.db.WithContext(ctx).First(&parent, *in.ParentID).Error; err != nil {
			return "", "", "", fmt.Errorf("%w: 父分类不存在", ErrInvalidInput)
		}
	}
	var existing model.Category
	err := s.db.WithContext(ctx).Where("slug = ? AND id <> ?", slug, excludeID).First(&existing).Error
	if err == nil {
		return "", "", "", fmt.Errorf("%w: 分类别名 %q 已被使用", ErrInvalidInput, slug)
	}
	if err != gorm.ErrRecordNotFound {
		return "", "", "", err
	}
	return name, slug, description, nil
}
