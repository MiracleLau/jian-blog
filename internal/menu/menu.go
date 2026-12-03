package menu

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"myblog/internal/model"

	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store { return &Store{db: db} }

type Item struct {
	Title    string
	URL      string
	Active   bool
	Children []Item
}

type Input struct {
	Title string
	URL   string
	Depth int
}

// List returns the items of one menu slug in display order.
func (s *Store) List(ctx context.Context, slug string) ([]Item, error) {
	rows, err := s.rows(ctx, slug)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, Item{Title: row.Title, URL: row.URL})
	}
	return items, nil
}

func (s *Store) rows(ctx context.Context, slug string) ([]model.MenuItem, error) {
	var rows []model.MenuItem
	err := s.db.WithContext(ctx).
		Joins("JOIN menus ON menus.id = menu_items.menu_id").
		Where("menus.slug = ?", slug).
		Order("menu_items.sort, menu_items.id").
		Find(&rows).Error
	return rows, err
}

// Tree returns one menu as nested items in display order.
func (s *Store) Tree(ctx context.Context, slug string) ([]Item, error) {
	rows, err := s.rows(ctx, slug)
	if err != nil {
		return nil, err
	}
	type node struct {
		item     Item
		children []uint
	}
	nodes := make(map[uint]*node, len(rows))
	roots := make([]uint, 0, len(rows))
	for _, row := range rows {
		nodes[row.ID] = &node{item: Item{Title: row.Title, URL: row.URL}}
	}
	for _, row := range rows {
		if row.ParentID != nil {
			if parent, ok := nodes[*row.ParentID]; ok {
				parent.children = append(parent.children, row.ID)
				continue
			}
		}
		roots = append(roots, row.ID)
	}
	var build func(id uint) Item
	build = func(id uint) Item {
		current := nodes[id].item
		for _, childID := range nodes[id].children {
			current.Children = append(current.Children, build(childID))
		}
		return current
	}
	items := make([]Item, 0, len(roots))
	for _, id := range roots {
		items = append(items, build(id))
	}
	return items, nil
}

// Save replaces all items of one menu, creating the menu when missing.
func (s *Store) Save(ctx context.Context, slug, name string, inputs []Input) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.Menu
		err := tx.Where("slug = ?", slug).First(&current).Error
		if err == gorm.ErrRecordNotFound {
			current = model.Menu{Slug: slug, Name: name}
			if err := tx.Create(&current).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := tx.Where("menu_id = ?", current.ID).Delete(&model.MenuItem{}).Error; err != nil {
			return err
		}
		var parents []uint
		for index, item := range inputs {
			title := strings.TrimSpace(item.Title)
			target := strings.TrimSpace(item.URL)
			if title == "" || target == "" {
				continue
			}
			if err := validateURL(target); err != nil {
				return fmt.Errorf("菜单「%s」：%w", title, err)
			}
			depth := item.Depth
			if depth < 0 {
				depth = 0
			}
			if depth > len(parents) {
				depth = len(parents)
			}
			var parentID *uint
			if depth > 0 {
				id := parents[depth-1]
				parentID = &id
			}
			row := model.MenuItem{
				MenuID: current.ID, ParentID: parentID,
				Title: title, URL: target, Sort: index,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			parents = append(parents[:depth], row.ID)
		}
		return nil
	})
}

func validateURL(raw string) error {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("链接需以 / 开头或使用 http(s)://")
	}
	return nil
}
