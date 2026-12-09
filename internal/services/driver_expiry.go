package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const driverExpiryNotificationType = "driver_document_expiry"
const driverExpiryBatchSize = 50

var driverExpiryLeadDays = [...]int{14, 7, 1}

type driverExpiryReminder struct {
	DocumentID uint      `gorm:"primaryKey;autoIncrement:false"`
	ExpiresOn  time.Time `gorm:"primaryKey"`
	LeadDays   int       `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt  time.Time
}

type driverExpiryCandidate struct {
	ID           uint
	DriverUserID int
}

type DriverExpiry struct {
	db            *gorm.DB
	notifications *NotificationSvc
}

func NewDriverExpiry(db *gorm.DB, notifications *NotificationSvc) *DriverExpiry {
	return &DriverExpiry{db: db, notifications: notifications}
}

// Run catches up at startup, then runs at midnight in India.
func (s *DriverExpiry) Run(ctx context.Context) {
	for ctx.Err() == nil {
		now := time.Now()
		delay := driverReviewDay(now).AddDate(0, 0, 1).Add(-driverIndiaOffset).Sub(now)
		if err := s.Sweep(ctx, now); err != nil && ctx.Err() == nil {
			slog.Warn("driver document expiry sweep failed")
			delay = min(delay, 5*time.Minute)
		}
		timer := time.NewTimer(delay - time.Since(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *DriverExpiry) Sweep(ctx context.Context, now time.Time) error {
	db, day := s.db.WithContext(ctx), driverReviewDay(now)
	if err := s.expireVerifiedDrivers(db, day, now.UTC()); err != nil {
		return err
	}
	due := make(map[string]int, len(driverExpiryLeadDays))
	dates := make([]string, 0, len(driverExpiryLeadDays))
	for _, days := range driverExpiryLeadDays {
		date := day.AddDate(0, 0, days).Format(time.DateOnly)
		dates = append(dates, date)
		due[date] = days
	}
	var after uint
	for {
		var docs []driverExpiryCandidate
		err := latestApprovedDriverDocuments(db).Select("d.id, d.driver_user_id").
			Where("a.expires_on IN ? AND d.id > ?", dates, after).
			Order("d.id").Limit(driverExpiryBatchSize).Find(&docs).Error
		if err != nil {
			return err
		}
		for _, doc := range docs {
			if err := s.remind(db, doc, due, now.UTC()); err != nil {
				return err
			}
			after = doc.ID
		}
		if len(docs) < driverExpiryBatchSize {
			return nil
		}
	}
}

func latestApprovedDriverDocuments(db *gorm.DB) *gorm.DB {
	return db.Table("driver_documents d").
		Joins("JOIN driver_document_decisions a ON a.document_id = d.id").
		Where("a.decision = ?", "approved").Where(latestDriverDocument)
}

func (s *DriverExpiry) expireVerifiedDrivers(db *gorm.DB, day, now time.Time) error {
	expired := latestApprovedDriverDocuments(db).Select("1").
		Where("d.driver_user_id = p.user_id AND a.expires_on < ?", day.Format(time.DateOnly))
	after := 0
	for {
		var owners []int
		err := db.Table("driver_profiles p").Where("p.status = ? AND p.user_id > ? AND EXISTS (?)", "verified", after, expired).
			Order("p.user_id").Limit(driverExpiryBatchSize).Pluck("p.user_id", &owners).Error
		if err != nil {
			return err
		}
		for _, owner := range owners {
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := lockDriverProfile(tx, owner); err != nil {
					if errors.Is(err, ErrDriverAdminTarget) {
						return nil
					}
					return err
				}
				status, err := driverDecisionStatus(tx, owner, day)
				if err != nil || status == "verified" {
					return err
				}
				return tx.Table("driver_profiles").Where("user_id = ? AND status = ?", owner, "verified").
					Updates(map[string]any{"status": "expired", "updated_at": now}).Error
			})
			if err != nil {
				return err
			}
			after = owner
		}
		if len(owners) < driverExpiryBatchSize {
			return nil
		}
	}
}

func (s *DriverExpiry) remind(db *gorm.DB, candidate driverExpiryCandidate, due map[string]int, now time.Time) error {
	var notice *models.Notification
	var payload map[string]any
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockDriverProfile(tx, candidate.DriverUserID); err != nil {
			if errors.Is(err, ErrDriverAdminTarget) {
				return nil
			}
			return err
		}
		var document struct {
			Kind      string
			ExpiresOn time.Time
		}
		err := latestApprovedDriverDocuments(tx).Select("d.kind, a.expires_on").
			Where("d.id = ? AND d.driver_user_id = ?", candidate.ID, candidate.DriverUserID).Take(&document).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		date := document.ExpiresOn.Format(time.DateOnly)
		days, ok := due[date]
		if !ok {
			return nil
		}
		marker := driverExpiryReminder{DocumentID: candidate.ID, ExpiresOn: document.ExpiresOn, LeadDays: days, CreatedAt: now}
		insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&marker)
		if insert.Error != nil || insert.RowsAffected == 0 {
			return insert.Error
		}
		payload = map[string]any{"document_kind": document.Kind, "expires_on": date, "days_remaining": days}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		notice = &models.Notification{UserID: uint(candidate.DriverUserID), Type: driverExpiryNotificationType,
			Title: "Driver document expiry reminder", Message: fmt.Sprintf("A driver document expires on %s.", date),
			Data: raw, CreatedAt: now, UpdatedAt: now}
		return tx.Create(notice).Error
	})
	if err == nil && notice != nil {
		s.notifications.deliverNotification(notice, payload)
	}
	return err
}
