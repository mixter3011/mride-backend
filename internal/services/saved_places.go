package services

import (
	"context"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SavedPlacesSvc struct {
	db *gorm.DB
}

func NewSavedPlacesSvc(db *gorm.DB) *SavedPlacesSvc {
	return &SavedPlacesSvc{db: db}
}

func (s *SavedPlacesSvc) List(ctx context.Context, userID uint) ([]models.SavedPlace, error) {
	places := make([]models.SavedPlace, 0)
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("id DESC").Find(&places).Error
	for i := range places {
		setPlaceUTC(&places[i])
	}
	return places, err
}

func (s *SavedPlacesSvc) Get(ctx context.Context, userID, id uint) (models.SavedPlace, error) {
	var place models.SavedPlace
	err := s.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Take(&place).Error
	setPlaceUTC(&place)
	return place, err
}

func (s *SavedPlacesSvc) Create(ctx context.Context, userID uint, place models.SavedPlace) (models.SavedPlace, error) {
	place.UserID = userID
	err := s.db.WithContext(ctx).Create(&place).Error
	setPlaceUTC(&place)
	return place, err
}

func (s *SavedPlacesSvc) Update(ctx context.Context, userID, id uint, input models.SavedPlace) (models.SavedPlace, error) {
	var place models.SavedPlace
	result := s.db.WithContext(ctx).Model(&place).Where("user_id = ? AND id = ?", userID, id).
		Clauses(clause.Returning{}).Updates(map[string]any{
		"label": input.Label, "address": input.Address,
		"latitude": input.Latitude, "longitude": input.Longitude,
	})
	setPlaceUTC(&place)
	return place, savedPlaceMutationError(result)
}

func (s *SavedPlacesSvc) Delete(ctx context.Context, userID, id uint) error {
	result := s.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Delete(&models.SavedPlace{})
	return savedPlaceMutationError(result)
}

func savedPlaceMutationError(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func setPlaceUTC(place *models.SavedPlace) {
	place.CreatedAt = place.CreatedAt.UTC()
	place.UpdatedAt = place.UpdatedAt.UTC()
}
