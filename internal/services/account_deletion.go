package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mride-backend/internal/models"
	"mride-backend/internal/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAccountPassword = errors.New("incorrect account password")

const deletedUserName = "Deleted user"

type AccountDeletion struct {
	auth          *AuthSvc
	notifications *NotificationSvc
	avatar        interface {
		DeleteAvatarObject(context.Context, string) error
	}
	documents interface {
		DeleteDriverDocument(context.Context, string) error
	}
}

func NewAccountDeletion(auth *AuthSvc, notifications *NotificationSvc) *AccountDeletion {
	return &AccountDeletion{auth: auth, notifications: notifications}
}

func (s *AccountDeletion) UseAvatarStorage(objects interface {
	DeleteAvatarObject(context.Context, string) error
}) { s.avatar = objects }

func (s *AccountDeletion) UseDocumentStorage(objects interface {
	DeleteDriverDocument(context.Context, string) error
}) {
	s.documents = objects
}

type accountObjectCleanupJob struct {
	StorageKind string `gorm:"primaryKey"`
	ObjectKey   string `gorm:"primaryKey"`
	DeleteAfter time.Time
}

func (s *AccountDeletion) Delete(ctx context.Context, userID uint, password string) error {
	var notices []models.Notification
	err := s.auth.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var profile models.UserProfile
		if err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND account_deleted_at IS NULL", userID).Take(&profile).Error; err != nil {
			return err
		}
		if !utils.CheckPwd(password, profile.PasswordHash) {
			return ErrAccountPassword
		}
		now := tx.NowFunc().UTC()
		if err := queueDeletedAccountObjects(tx, profile, now); err != nil {
			return err
		}
		var err error
		notices, err = cancelDeletedAccountRides(tx, userID, now)
		if err != nil {
			return err
		}
		if err := purgeAccountRecords(tx, profile, now); err != nil {
			return err
		}
		digest := hmac.New(sha256.New, s.auth.jwtSvc.secret)
		fmt.Fprintf(digest, "mride:account-deletion:v1:%d", userID)
		return tx.Table("account_deletion_audits").Create(map[string]any{
			"account_digest": hex.EncodeToString(digest.Sum(nil)), "deleted_at": now,
		}).Error
	})
	if err == nil && s.notifications != nil {
		for i := range notices {
			var data models.NotificationData
			_ = json.Unmarshal(notices[i].Data, &data)
			s.notifications.deliverNotification(&notices[i], data)
		}
	}
	return err
}

func queueDeletedAccountObjects(tx *gorm.DB, profile models.UserProfile, now time.Time) error {
	var jobs []accountObjectCleanupJob
	if validPublishedAvatar(profile.ID, profile.AvatarSource, profile.AvatarKey) {
		jobs = append(jobs, accountObjectCleanupJob{"avatar", *profile.AvatarKey, now})
	}
	var keys []string
	if err := tx.Table("driver_documents").Where("driver_user_id = ?", profile.ID).Pluck("object_key", &keys).Error; err != nil {
		return err
	}
	for _, key := range keys {
		jobs = append(jobs, accountObjectCleanupJob{"driver_document", key, now})
	}
	var intents []models.UploadIntent
	if err := tx.Where("user_id = ?", profile.ID).Find(&intents).Error; err != nil {
		return err
	}
	for _, intent := range intents {
		kind := "avatar"
		switch {
		case intent.Kind == avatarUpload:
		case strings.HasPrefix(intent.Kind, driverDocumentIntentPrefix):
			kind = "driver_document"
		default:
			return errors.New("unknown account upload kind")
		}
		due := now
		if intent.ExpiresAt.After(due) {
			due = intent.ExpiresAt
		}
		jobs = append(jobs, accountObjectCleanupJob{kind, intent.ObjectKey, due})
	}
	if len(jobs) == 0 {
		return nil
	}
	return tx.Table("account_object_cleanup_jobs").Clauses(clause.OnConflict{DoNothing: true}).
		CreateInBatches(jobs, 100).Error
}

func cancelDeletedAccountRides(tx *gorm.DB, userID uint, now time.Time) ([]models.Notification, error) {
	var rides []uint
	if err := tx.Model(&models.Ride{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND status IN ? AND departure_time >= ?", userID, []string{"active", "scheduled"}, now).
		Order("id").Pluck("id", &rides).Error; err != nil {
		return nil, err
	}
	var subscriptions []uint
	if err := tx.Model(&models.RideSubscription{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND status = ?", userID, "active").Order("id").Pluck("id", &subscriptions).Error; err != nil {
		return nil, err
	}
	var passengers []models.RidePassenger
	if len(rides) > 0 {
		if err := tx.Model(&models.Ride{}).Where("id IN ?", rides).Update("status", "cancelled").Error; err != nil {
			return nil, err
		}
		if err := tx.Table("ride_passengers rp").Select("rp.ride_id, rp.passenger_id").
			Joins("JOIN users u ON u.id = rp.passenger_id AND u.account_deleted_at IS NULL").
			Where("rp.ride_id IN ? AND rp.status = ? AND rp.passenger_id <> ?", rides, "active", userID).Find(&passengers).Error; err != nil {
			return nil, err
		}
	}
	var subscribers []models.SubscriptionSubscriber
	if len(subscriptions) > 0 {
		if err := tx.Model(&models.RideSubscription{}).Where("id IN ?", subscriptions).Update("status", "cancelled").Error; err != nil {
			return nil, err
		}
		if err := tx.Table("subscription_subscribers ss").Select("ss.subscription_id, ss.subscriber_id").
			Joins("JOIN users u ON u.id = ss.subscriber_id AND u.account_deleted_at IS NULL").
			Where("ss.subscription_id IN ? AND ss.status = ? AND ss.subscriber_id <> ?", subscriptions, "active", userID).Find(&subscribers).Error; err != nil {
			return nil, err
		}
	}
	notices := make([]models.Notification, 0, len(passengers)+len(subscribers))
	for _, passenger := range passengers {
		notices = append(notices, accountCancellation(passenger.PassengerID, passenger.RideID, models.NotificationTypeRideDelete, "Ride cancelled"))
	}
	for _, subscriber := range subscribers {
		notices = append(notices, accountCancellation(subscriber.SubscriberID, subscriber.SubscriptionID, "subscription_deleted", "Recurring ride cancelled"))
	}
	if len(notices) > 0 {
		if err := tx.CreateInBatches(&notices, 100).Error; err != nil {
			return nil, err
		}
	}
	return notices, nil
}

func accountCancellation(recipient, rideID uint, kind, title string) models.Notification {
	data, _ := json.Marshal(models.NotificationData{RideID: rideID, ActionType: "delete"})
	return models.Notification{UserID: recipient, Type: kind, Title: title,
		Message: "The driver deleted their account and the ride was cancelled.", Data: data}
}

func purgeAccountRecords(tx *gorm.DB, profile models.UserProfile, now time.Time) error {
	id := profile.ID
	// Delete owned data and retain shared records, whose joins point at the
	// anonymous user row. Deleting driver profiles also clears vehicle linkage.
	owned := []struct{ table, column string }{
		{"device_tokens", "user_id"}, {"push_notification_logs", "user_id"},
		{"notification_preferences", "user_id"}, {"notifications", "user_id"},
		{"ride_passengers", "passenger_id"}, {"subscription_subscribers", "subscriber_id"},
		{"subscription_notifications", "subscriber_id"}, {"chat_read_statuses", "user_id"},
		{"subscription_chat_read_statuses", "user_id"}, {"user_connections", "user_id"},
		{"connection_logs", "user_id"}, {"pending_phone_updates", "user_id"},
		{"otp_challenges", "user_id"}, {"account_email_verifications", "user_id"},
		{"ride_idempotency", "user_id"}, {"upload_intents", "user_id"},
		{"user_place_settings", "user_id"}, {"saved_places", "user_id"},
		{"auth_refresh_families", "user_id"}, {"driver_profiles", "user_id"},
	}
	for _, row := range owned {
		// Table and column names are fixed above. Every deletion is account scoped.
		if err := tx.Exec("DELETE FROM "+row.table+" WHERE "+row.column+" = ?", id).Error; err != nil {
			return err
		}
	}
	legacy := tx.Where("email = ?", profile.Email)
	if profile.Phone != nil && *profile.Phone != "" {
		legacy = legacy.Or("phone = ?", *profile.Phone)
	}
	if err := legacy.Delete(&models.OTP{}).Error; err != nil {
		return err
	}
	if err := tx.Table("driver_admin_actions").Where("actor_user_id = ?", id).Update("actor_user_id", nil).Error; err != nil {
		return err
	}
	for _, table := range []string{"ride_chats", "subscription_chats"} {
		if err := tx.Table(table).Where("sender_id = ?", id).Update("message", deletedUserName).Error; err != nil {
			return err
		}
	}
	for _, table := range []string{"rides", "ride_subscriptions"} {
		updates := map[string]any{"car_number": "", "car_model": ""}
		if table == "ride_subscriptions" {
			updates["title"], updates["description"] = deletedUserName, ""
		}
		if err := tx.Table(table).Where("user_id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
	}
	if err := anonymizeAccountNotificationActors(tx, id); err != nil {
		return err
	}
	return tx.Table("users").Where("id = ?", id).Updates(map[string]any{
		"full_name": deletedUserName, "email": uuid.NewString() + "@deleted.invalid",
		"password_hash": "", "phone": nil, "phone_verified": false, "latitude": nil, "longitude": nil,
		"refresh_token": "", "refresh_token_expiry": time.Time{},
		"avatar_key": nil, "avatar_source": "none", "avatar_updated_at": nil,
		"account_deleted_at": now, "updated_at": now,
	}).Error
}

func anonymizeAccountNotificationActors(tx *gorm.DB, userID uint) error {
	id := fmt.Sprint(userID)
	for after := uint(0); ; {
		var items []models.Notification
		if err := tx.Select("id", "data").Where("id > ?", after).
			Where("(data->>'user_id' = ? OR data->>'actor_id' = ?)", id, id).
			Order("id").Limit(100).Find(&items).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			// Keep only known navigation targets from older payloads.
			var data struct {
				RideID         uint   `json:"ride_id,omitempty"`
				SubscriptionID uint   `json:"subscription_id,omitempty"`
				ActorName      string `json:"actor_name"`
			}
			_ = json.Unmarshal(item.Data, &data)
			data.ActorName = deletedUserName
			payload, _ := json.Marshal(data)
			if err := tx.Model(&item).Updates(map[string]any{
				"data": json.RawMessage(payload), "message": "Activity from a deleted account.",
			}).Error; err != nil {
				return err
			}
			after = item.ID
		}
	}
}

func (s *AccountDeletion) CleanObjects(ctx context.Context) error {
	db := s.auth.db.WithContext(ctx)
	var jobs []accountObjectCleanupJob
	if err := db.Table("account_object_cleanup_jobs").Where("delete_after <= ?", db.NowFunc().UTC()).
		Order("delete_after").Limit(50).Find(&jobs).Error; err != nil {
		return err
	}
	var failed bool
	for _, job := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var err error
		switch {
		case job.StorageKind == "avatar" && s.avatar != nil:
			err = s.avatar.DeleteAvatarObject(ctx, job.ObjectKey)
		case job.StorageKind == "driver_document" && s.documents != nil:
			err = s.documents.DeleteDriverDocument(ctx, job.ObjectKey)
		default:
			err = errors.New("storage unavailable")
		}
		row := db.Table("account_object_cleanup_jobs").Where("storage_kind = ? AND object_key = ? AND delete_after = ?",
			job.StorageKind, job.ObjectKey, job.DeleteAfter)
		if err == nil {
			err = row.Delete(&accountObjectCleanupJob{}).Error
		} else {
			failed = true
			err = row.Update("delete_after", db.NowFunc().UTC().Add(5*time.Minute)).Error
		}
		if err != nil {
			return err
		}
	}
	if failed {
		return errors.New("account object cleanup deferred")
	}
	return nil
}
