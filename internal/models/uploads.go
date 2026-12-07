package models

import "time"

type UploadIntent struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	UserID      int
	Kind        string
	ObjectKey   string
	ContentType string
	SizeBytes   int64
	CreatedAt   time.Time
	ExpiresAt   time.Time
	ConsumedAt  *time.Time
}
