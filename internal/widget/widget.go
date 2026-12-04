package widget

import (
	"context"
	"time"

	"gorm.io/gorm"
)

var Types = []string{"recent_posts", "categories", "tags", "links", "custom"}

type Widget struct {
	ID        uint      `gorm:"primaryKey"`
	Area      string    `gorm:"not null;index"`
	Type      string    `gorm:"not null"`
	Title     string    `gorm:"not null;default:''"`
	Config    string    `gorm:"not null;default:''"`
	Sort      int       `gorm:"not null;default:0"`
	Enabled   bool      `gorm:"not null;default:true"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (Widget) TableName() string { return "widgets" }

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) List(ctx context.Context, enabledOnly bool) ([]Widget, error) {
	var items []Widget
	query := s.db.WithContext(ctx).Order("area, sort, id")
	if enabledOnly {
		query = query.Where("enabled = ?", true)
	}
	err := query.Find(&items).Error
	return items, err
}

func (s *Store) Create(ctx context.Context, item Widget) (*Widget, error) {
	now := time.Now().UTC()
	item.CreatedAt = now
	item.UpdatedAt = now
	item.Enabled = true
	var max struct{ Value int }
	s.db.WithContext(ctx).Model(&Widget{}).Where("area = ?", item.Area).
		Select("COALESCE(MAX(sort), 0) AS value").Scan(&max)
	item.Sort = max.Value + 1
	if err := s.db.WithContext(ctx).Create(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) SetEnabled(ctx context.Context, id uint, enabled bool) error {
	return s.db.WithContext(ctx).Model(&Widget{}).Where("id = ?", id).
		Updates(map[string]any{"enabled": enabled, "updated_at": time.Now().UTC()}).Error
}

func (s *Store) Update(ctx context.Context, id uint, title, config string) error {
	return s.db.WithContext(ctx).Model(&Widget{}).Where("id = ?", id).
		Updates(map[string]any{
			"title": title, "config": config, "updated_at": time.Now().UTC(),
		}).Error
}

func (s *Store) Move(ctx context.Context, id uint, direction int) error {
	var item Widget
	if err := s.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return err
	}
	var neighbour Widget
	query := s.db.WithContext(ctx).Where("area = ? AND id <> ?", item.Area, item.ID)
	if direction < 0 {
		query = query.Where("sort < ?", item.Sort).Order("sort DESC")
	} else {
		query = query.Where("sort > ?", item.Sort).Order("sort ASC")
	}
	if err := query.First(&neighbour).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil
		}
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Model(&Widget{}).Where("id = ?", item.ID).
			Updates(map[string]any{"sort": neighbour.Sort, "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Model(&Widget{}).Where("id = ?", neighbour.ID).
			Updates(map[string]any{"sort": item.Sort, "updated_at": now}).Error
	})
}

func (s *Store) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Delete(&Widget{}, id).Error
}
