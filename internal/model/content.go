package model

import (
	"time"

	"gorm.io/gorm"
)

const (
	KindPost = "post"
	KindPage = "page"

	FormatMarkdown = "markdown"
	FormatHTML     = "html"

	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusScheduled = "scheduled"

	VisibilityPublic   = "public"
	VisibilityPassword = "password"
	VisibilityPrivate  = "private"
)

type Content struct {
	ID       uint   `gorm:"primaryKey"`
	Kind     string `gorm:"not null"` // post / page
	Title    string `gorm:"not null"`
	Path     string `gorm:"not null"` // unique among non-deleted rows
	Format   string `gorm:"not null"` // markdown
	Markdown string `gorm:"not null;default:''"`
	HTML     string `gorm:"not null;default:''"`
	Text     string `gorm:"not null;default:''"`
	TOCJSON  string `gorm:"not null;default:''"`
	Summary  string `gorm:"not null;default:''"`
	Cover    string `gorm:"not null;default:''"`
	Status   string `gorm:"not null;default:draft"` // draft / published / scheduled

	Visibility   string `gorm:"not null;default:public"` // public / password / private
	PasswordHash string `gorm:"not null;default:''"`

	PublishedAt *time.Time
	CreatedAt   time.Time      `gorm:"not null"`
	UpdatedAt   time.Time      `gorm:"not null"`
	DeletedAt   gorm.DeletedAt `gorm:"index"`

	Pinned     bool  `gorm:"not null;default:false"`
	Views      int64 `gorm:"not null;default:0"`
	CategoryID *uint
	Template   string `gorm:"not null;default:''"`
	MetaJSON   string `gorm:"not null;default:''"`
	AuthorID   uint   `gorm:"not null"`
}

type Category struct {
	ID          uint `gorm:"primaryKey"`
	ParentID    *uint
	Name        string    `gorm:"not null"`
	Slug        string    `gorm:"not null;uniqueIndex"`
	Description string    `gorm:"not null;default:''"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

type Tag struct {
	ID        uint      `gorm:"primaryKey"`
	Name      string    `gorm:"not null"`
	Slug      string    `gorm:"not null;uniqueIndex"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

type ContentTag struct {
	ContentID uint `gorm:"primaryKey"`
	TagID     uint `gorm:"primaryKey"`
}

type Redirect struct {
	ID        uint      `gorm:"primaryKey"`
	FromPath  string    `gorm:"not null;uniqueIndex"`
	ToPath    string    `gorm:"not null"`
	Code      int       `gorm:"not null;default:301"`
	CreatedAt time.Time `gorm:"not null"`
}

type Revision struct {
	ID        uint      `gorm:"primaryKey"`
	ContentID uint      `gorm:"not null;index"`
	Title     string    `gorm:"not null;default:''"`
	Format    string    `gorm:"not null;default:''"`
	Markdown  string    `gorm:"not null;default:''"`
	HTML      string    `gorm:"not null;default:''"`
	Note      string    `gorm:"not null;default:''"`
	CreatedAt time.Time `gorm:"not null"`
}

type Media struct {
	ID           uint      `gorm:"primaryKey"`
	Path         string    `gorm:"not null;uniqueIndex"`
	ThumbPath    string    `gorm:"not null;default:''"`
	MIME         string    `gorm:"not null"`
	Size         int64     `gorm:"not null;default:0"`
	Width        int       `gorm:"not null;default:0"`
	Height       int       `gorm:"not null;default:0"`
	OriginalName string    `gorm:"not null"`
	Hash         string    `gorm:"not null;default:''"`
	CreatedAt    time.Time `gorm:"not null"`
}

func (Media) TableName() string { return "media" }

type Menu struct {
	ID        uint      `gorm:"primaryKey"`
	Name      string    `gorm:"not null"`
	Slug      string    `gorm:"not null;uniqueIndex"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

type MenuItem struct {
	ID        uint `gorm:"primaryKey"`
	MenuID    uint `gorm:"not null;index"`
	ParentID  *uint
	ContentID *uint
	URL       string    `gorm:"not null;default:''"`
	Title     string    `gorm:"not null"`
	Target    string    `gorm:"not null;default:''"`
	Sort      int       `gorm:"not null;default:0"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}
