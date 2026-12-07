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

type UserPlaceSettings struct {
	UserID      uint  `gorm:"primaryKey;autoIncrement:false" json:"-"`
	HomePlaceID *uint `json:"home_place_id"`
	WorkPlaceID *uint `json:"work_place_id"`
}

type PlaceSettingsView struct {
	Home *SavedPlace `json:"home"`
	Work *SavedPlace `json:"work"`
}
