package content

import (
	"context"

	"myblog/internal/model"

	"gorm.io/gorm"
)

// SaveRevision stores a snapshot and drops all but the newest keep rows.
func (s *Store) SaveRevision(ctx context.Context, rev model.Revision, keep int) error {
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = s.now().UTC()
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		if keep <= 0 {
			return nil
		}
		var ids []uint
		if err := tx.Model(&model.Revision{}).Where("content_id = ?", rev.ContentID).
			Order("created_at DESC, id DESC").Limit(keep).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Where("content_id = ? AND id NOT IN ?", rev.ContentID, ids).
			Delete(&model.Revision{}).Error
	})
}

func (s *Store) Revisions(ctx context.Context, contentID uint, limit int) ([]model.Revision, error) {
	var items []model.Revision
	query := s.db.WithContext(ctx).Where("content_id = ?", contentID).Order("created_at DESC, id DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	err := query.Find(&items).Error
	return items, err
}

func (s *Store) Revision(ctx context.Context, contentID, revisionID uint) (*model.Revision, error) {
	var rev model.Revision
	if err := s.db.WithContext(ctx).Where("content_id = ? AND id = ?", contentID, revisionID).First(&rev).Error; err != nil {
		return nil, notFound(err)
	}
	return &rev, nil
}
