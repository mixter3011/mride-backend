package services

import (
	"context"
	"errors"
	"maps"

	"mride-backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AccountPreferenceUpdate struct {
	RideActivity        *bool `json:"ride_activity"`
	ChatMessages        *bool `json:"chat_messages"`
	RideReminders       *bool `json:"ride_reminders"`
	ReminderLeadMinutes *int  `json:"reminder_lead_minutes"`
}

type AccountPreferences struct {
	RideActivity        bool `json:"ride_activity"`
	ChatMessages        bool `json:"chat_messages"`
	RideReminders       bool `json:"ride_reminders"`
	ReminderLeadMinutes int  `json:"reminder_lead_minutes"`
}

var ErrInvalidReminderLead = errors.New("reminder lead must be 10, 15, 30 or 60 minutes")

var rideActivityColumns = [...]string{"ride_join_enabled", "ride_leave_enabled", "ride_delete_enabled",
	"ride_start_enabled", "ride_complete_enabled", "subscription_join_enabled", "subscription_leave_enabled"}

func (a *AuthSvc) AccountPreferences(ctx context.Context, userID uint) (AccountPreferences, error) {
	prefs, err := notificationPreferences(a.db.WithContext(ctx), userID)
	return accountPreferenceView(prefs), err
}

func (a *AuthSvc) UpdateAccountPreferences(ctx context.Context, userID uint, req AccountPreferenceUpdate) (AccountPreferences, error) {
	updates := map[string]any{}
	if req.ReminderLeadMinutes != nil {
		switch *req.ReminderLeadMinutes {
		case 10, 15, 30, 60:
			updates["reminder_lead_minutes"] = *req.ReminderLeadMinutes
		default:
			return AccountPreferences{}, ErrInvalidReminderLead
		}
	}
	if req.RideActivity != nil {
		for _, column := range rideActivityColumns {
			updates[column] = *req.RideActivity
		}
	}
	if req.ChatMessages != nil {
		updates["chat_message_enabled"] = *req.ChatMessages
	}
	if req.RideReminders != nil {
		updates["subscription_reminder_enabled"] = *req.RideReminders
	}
	var view AccountPreferences
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("account_deleted_at IS NULL").Take(&user, userID).Error; err != nil {
			return err
		}
		if len(updates) != 0 {
			updates["updated_at"] = tx.NowFunc().UTC()
			insert := maps.Clone(updates)
			insert["user_id"], insert["created_at"] = userID, updates["updated_at"]
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "user_id"}}, DoUpdates: clause.Assignments(updates),
			}).Model(&NotificationPreference{}).Create(insert).Error; err != nil {
				return err
			}
		}
		prefs, err := notificationPreferences(tx, userID)
		view = accountPreferenceView(prefs)
		return err
	})
	return view, err
}

func accountPreferenceView(prefs NotificationPreference) AccountPreferences {
	return AccountPreferences{
		RideActivity: prefs.RideJoinEnabled && prefs.RideLeaveEnabled && prefs.RideDeleteEnabled &&
			prefs.RideStartEnabled && prefs.RideCompleteEnabled && prefs.SubscriptionJoinEnabled && prefs.SubscriptionLeaveEnabled,
		ChatMessages: prefs.ChatMessageEnabled, RideReminders: prefs.SubscriptionReminderEnabled,
		ReminderLeadMinutes: prefs.ReminderLeadMinutes,
	}
}
