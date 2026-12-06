package models

import "time"

type PlacePoint struct {
	Address   string  `json:"address"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type SavedPlace struct {
	ID     uint   `json:"id" gorm:"primaryKey"`
	UserID uint   `json:"-"`
	Label  string `json:"label"`
	PlacePoint
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
