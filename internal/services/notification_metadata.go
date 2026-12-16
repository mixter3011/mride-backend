package services

import (
	"encoding/json"
	"fmt"

	"mride-backend/internal/models"
)

func notificationListItem(notification models.Notification) models.NotificationListItem {
	notification.CreatedAt = notification.CreatedAt.UTC()
	notification.UpdatedAt = notification.UpdatedAt.UTC()
	item := models.NotificationListItem{
		Notification: notification, TimestampUnknown: notification.CreatedAt.IsZero(),
	}
	if !json.Valid(notification.Data) {
		item.Data = nil
		return item
	}

	var data struct {
		models.NotificationData
		SenderID         uint   `json:"sender_id"`
		SenderName       string `json:"sender_name"`
		ConversationKind string `json:"conversation_kind"`
	}
	if json.Unmarshal(notification.Data, &data) != nil || data.RideID == 0 {
		return item
	}

	metadata := models.NotificationMetadata{ActorID: data.UserID, ActorName: data.UserName, Action: data.ActionType}
	switch notification.Type {
	case models.NotificationTypeRideJoin, models.NotificationTypeRideLeave, models.NotificationTypeRideDelete, models.NotificationTypeRideCancelled,
		models.NotificationTypeRideStarted, models.NotificationTypeRideCompleted:
		metadata.RideID = data.RideID
		item.DeepLink = fmt.Sprintf("/rides/%d", data.RideID)
	case "subscription_join", "subscription_leave", "subscription_deleted", "subscription_ride_reminder", "subscription_updated":
		metadata.SubscriptionID = data.RideID
		item.DeepLink = fmt.Sprintf("/subscriptions/%d", data.RideID)
	case "chat_message":
		metadata.ActorID, metadata.ActorName, metadata.Action = data.SenderID, data.SenderName, "chat_message"
		// Legacy chat rows share the same ID field across both conversation kinds.
		switch data.ConversationKind {
		case "ride":
			metadata.RideID = data.RideID
			item.DeepLink = fmt.Sprintf("/rides/%d/chat", data.RideID)
		case "subscription":
			metadata.SubscriptionID = data.RideID
			item.DeepLink = fmt.Sprintf("/subscriptions/%d/chat", data.RideID)
		}
	default:
		return item
	}
	item.Metadata = &metadata
	return item
}
