package model

import "time"

type User struct {
	ID           uint   `gorm:"primaryKey"`
	Username     string `gorm:"not null;uniqueIndex"`
	PasswordHash string `gorm:"not null"`
	TOTPSecret   string
	CreatedAt    time.Time `gorm:"not null"`
	UpdatedAt    time.Time `gorm:"not null"`
}

type Session struct {
	ID        uint   `gorm:"primaryKey"`
	TokenHash string `gorm:"not null;uniqueIndex"`
	UserID    uint   `gorm:"not null;index"`
	ExpiresAt time.Time
	IP        string
	UserAgent string
	CreatedAt time.Time `gorm:"not null"`
}

type Setting struct {
	Key       string `gorm:"primaryKey;size:128"`
	Value     string `gorm:"not null"`
	UpdatedAt time.Time
}
