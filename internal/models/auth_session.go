package models

import "time"

type AuthRefreshFamily struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	UserID    uint
	ExpiresAt time.Time
	RevokedAt *time.Time
	Rotating  bool
	Legacy    bool
}

type AuthRefreshToken struct {
	Digest   string `gorm:"type:char(64);primaryKey"`
	FamilyID string `gorm:"type:uuid"`
	UsedAt   *time.Time
}

type RefreshResp struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token,omitempty"`
}
