package services

import (
	"context"
	"errors"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *SavedPlacesSvc) GetSettings(ctx context.Context, userID uint) (models.PlaceSettingsView, error) {
	db := s.db.WithContext(ctx)
	var settings models.UserPlaceSettings
	err := db.Where("user_id = ?", userID).Take(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.PlaceSettingsView{}, nil
	}
	if err != nil {
		return models.PlaceSettingsView{}, err
	}
	return resolvePlaceSettings(db, settings, false)
}

func (s *SavedPlacesSvc) SaveSettings(ctx context.Context, userID uint, settings models.UserPlaceSettings) (models.PlaceSettingsView, error) {
	settings.UserID = userID
	var view models.PlaceSettingsView
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		view, err = resolvePlaceSettings(tx, settings, true)
		if err != nil {
			return err
		}
		if (settings.HomePlaceID != nil && view.Home == nil) || (settings.WorkPlaceID != nil && view.Work == nil) {
			return gorm.ErrRecordNotFound
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"home_place_id", "work_place_id"}),
		}).Create(&settings).Error
	})
	return view, err
}

func resolvePlaceSettings(db *gorm.DB, settings models.UserPlaceSettings, lock bool) (models.PlaceSettingsView, error) {
	var view models.PlaceSettingsView
	var ids []uint
	for _, id := range []*uint{settings.HomePlaceID, settings.WorkPlaceID} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	if len(ids) == 0 {
		return view, nil
	}
	query := db.Where("user_id = ? AND id IN ?", settings.UserID, ids).Order("id")
	if lock {
		query = query.Clauses(clause.Locking{Strength: "KEY SHARE"})
	}
	var places []models.SavedPlace
	if err := query.Find(&places).Error; err != nil {
		return view, err
	}
	for i := range places {
		place := &places[i]
		setPlaceUTC(place)
		if settings.HomePlaceID != nil && *settings.HomePlaceID == place.ID {
			view.Home = place
		}
		if settings.WorkPlaceID != nil && *settings.WorkPlaceID == place.ID {
			view.Work = place
		}
	}
	return view, nil
}
