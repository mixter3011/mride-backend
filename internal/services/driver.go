package services

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"
)

type DriverSvc struct {
	db *gorm.DB
}

func NewDriverSvc(db *gorm.DB) *DriverSvc {
	return &DriverSvc{db: db}
}

func (s *DriverSvc) Status(ctx context.Context, userID int) (string, error) {
	var status string
	err := s.db.WithContext(ctx).Table("driver_profiles").Select("status").
		Where("user_id = ?", userID).Row().Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "not_started", nil
	}
	return status, err
}
