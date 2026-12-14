package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"mride-backend/internal/models"

	"gorm.io/gorm"
)

type NotificationSvc struct {
	db                  *gorm.DB
	webSocketSvc        WebSocketInterface
	pushNotificationSvc *PushNotificationSvc
}

func NewNotificationSvc(db *gorm.DB, webSocketSvc WebSocketInterface) *NotificationSvc {
	return &NotificationSvc{
		db:           db,
		webSocketSvc: webSocketSvc,
	}
}

func (n *NotificationSvc) SetPushNotificationService(pushSvc *PushNotificationSvc) {
	n.pushNotificationSvc = pushSvc
}

func (n *NotificationSvc) CreateRideJoinNotification(driverID, rideID, passengerID uint, passengerName string) error {
	title := "New Passenger Joined"
	message := fmt.Sprintf("%s joined your ride", passengerName)

	data := models.NotificationData{
		RideID:     rideID,
		UserID:     passengerID,
		UserName:   passengerName,
		ActionType: "join",
	}

	return n.createAndSendNotification(driverID, models.NotificationTypeRideJoin, title, message, data)
}

func (n *NotificationSvc) CreateRideLeaveNotification(driverID, rideID, passengerID uint, passengerName string) error {
	title := "Passenger Left"
	message := fmt.Sprintf("%s left your ride", passengerName)

	data := models.NotificationData{
		RideID:     rideID,
		UserID:     passengerID,
		UserName:   passengerName,
		ActionType: "leave",
	}

	return n.createAndSendNotification(driverID, models.NotificationTypeRideLeave, title, message, data)
}

func (n *NotificationSvc) CreateRideDeletedNotification(passengerID, rideID, driverID uint) error {
	var user models.User
	var driverName string = "Driver"

	if err := n.db.Select("full_name").First(&user, driverID).Error; err == nil {
		driverName = user.FullName
	}

	title := "Ride Cancelled"
	message := fmt.Sprintf("The ride you joined has been cancelled by %s", driverName)

	data := models.NotificationData{
		RideID:     rideID,
		UserID:     driverID,
		UserName:   driverName,
		ActionType: "delete",
	}

	return n.createAndSendNotification(passengerID, models.NotificationTypeRideDelete, title, message, data)
}

func (n *NotificationSvc) CreateRideStartedNotification(passengerID, rideID, driverID uint) error {
	var user models.User
	var driverName string = "Driver"

	if err := n.db.Select("full_name").First(&user, driverID).Error; err == nil {
		driverName = user.FullName
	}

	title := "Ride Started"
	message := fmt.Sprintf("Your ride with %s has started", driverName)

	data := models.NotificationData{
		RideID:     rideID,
		UserID:     driverID,
		UserName:   driverName,
		ActionType: "started",
	}

	return n.createAndSendNotification(passengerID, models.NotificationTypeRideStarted, title, message, data)
}

func (n *NotificationSvc) CreateRideCompletedNotification(passengerID, rideID, driverID uint) error {
	var user models.User
	var driverName string = "Driver"

	if err := n.db.Select("full_name").First(&user, driverID).Error; err == nil {
		driverName = user.FullName
	}

	title := "Ride Completed"
	message := fmt.Sprintf("Your ride with %s has been completed", driverName)

	data := models.NotificationData{
		RideID:     rideID,
		UserID:     driverID,
		UserName:   driverName,
		ActionType: "completed",
	}

	return n.createAndSendNotification(passengerID, models.NotificationTypeRideCompleted, title, message, data)
}

func (n *NotificationSvc) createAndSendNotification(userID uint, notificationType, title, message string, data any) error {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return err
	}

	notification := models.Notification{
		UserID:  userID,
		Type:    notificationType,
		Title:   title,
		Message: message,
		Data:    dataJSON,
		Read:    false,
	}

	if err := n.db.Create(&notification).Error; err != nil {
		return err
	}

	n.deliverNotification(&notification)
	return nil
}

// deliverNotification delivers an already committed in-app notification.
func (n *NotificationSvc) deliverNotification(notification *models.Notification) {
	if !n.publishNotification(notification) && n.pushNotificationSvc != nil {
		go n.pushNotificationSvc.SendPushNotification(notification.UserID, notification)
	}
}

func (n *NotificationSvc) publishNotification(notification *models.Notification) bool {
	userID := notification.UserID
	if n.webSocketSvc == nil || !n.webSocketSvc.IsUserOnline(int(userID)) {
		return false
	}
	// Keep the legacy metadata keys at their original location.
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(notification.Data))
	decoder.UseNumber()
	_ = decoder.Decode(&data)
	if data == nil {
		data = make(map[string]any, 2)
	}
	data["notification"] = notificationListItem(*notification)
	if count, err := n.GetUnreadCount(userID); err == nil {
		data["unread_count"] = count
	} else {
		log.Printf("Failed to count unread notifications for user %d: %v", userID, err)
	}
	message := WSMessage{
		Type: "notification", Title: notification.Title, Message: notification.Message, Data: data,
	}
	if err := n.webSocketSvc.SendToUser(int(userID), message); err != nil {
		log.Printf("Failed to send WebSocket notification: %v", err)
	}
	return true
}

func (n *NotificationSvc) GetUserNotifications(userID uint, limit, offset int) (*models.NotificationsResp, error) {
	if limit <= 0 {
		limit = 20
	}

	var notifications []models.Notification
	if err := n.db.Where("user_id = ?", userID).
		Order("created_at DESC NULLS LAST, id DESC").
		Limit(limit).
		Offset(offset).
		Find(&notifications).Error; err != nil {
		return nil, err
	}

	var unreadCount int64
	if err := n.db.Model(&models.Notification{}).
		Where("user_id = ? AND read = ?", userID, false).
		Count(&unreadCount).Error; err != nil {
		unreadCount = 0
	}

	items := make([]models.NotificationListItem, 0, len(notifications))
	for _, notification := range notifications {
		items = append(items, notificationListItem(notification))
	}

	return &models.NotificationsResp{
		Notifications: items,
		UnreadCount:   int(unreadCount),
	}, nil
}

func (n *NotificationSvc) MarkAsRead(userID, notificationID uint) error {
	result := n.db.Model(&models.Notification{}).
		Where("id = ? AND user_id = ? AND read = ?", notificationID, userID, false).
		Update("read", true)
	return n.publishNotificationRead(userID, result)
}

func (n *NotificationSvc) MarkAllAsRead(userID uint) error {
	result := n.db.Model(&models.Notification{}).
		Where("user_id = ? AND read = ?", userID, false).
		Update("read", true)
	return n.publishNotificationRead(userID, result)
}

func (n *NotificationSvc) publishNotificationRead(userID uint, result *gorm.DB) error {
	if result.Error != nil || result.RowsAffected == 0 ||
		n.webSocketSvc == nil || !n.webSocketSvc.IsUserOnline(int(userID)) {
		return result.Error
	}
	count, err := n.GetUnreadCount(userID)
	if err != nil {
		log.Printf("Failed to count unread notifications for user %d: %v", userID, err)
		return nil
	}
	if err := n.webSocketSvc.SendToUser(int(userID), WSMessage{
		Type: "unread_counts", Data: map[string]int{"notifications": count},
	}); err != nil {
		log.Printf("Failed to send WebSocket unread count: %v", err)
	}
	return nil
}

func (n *NotificationSvc) GetUnreadCount(userID uint) (int, error) {
	var count int64
	err := n.db.Model(&models.Notification{}).
		Where("user_id = ? AND read = ?", userID, false).
		Count(&count).Error
	return int(count), err
}

func (n *NotificationSvc) CreateSubscriptionJoinNotification(ownerID, subscriptionID, subscriberID uint, subscriberName string) error {
	data := models.NotificationData{
		RideID:     subscriptionID,
		UserID:     subscriberID,
		UserName:   subscriberName,
		ActionType: "subscribe",
	}
	return n.createAndSendNotification(ownerID, "subscription_join", "New Subscriber",
		fmt.Sprintf("%s has subscribed to your ride", subscriberName), data)
}

func (n *NotificationSvc) CreateSubscriptionLeaveNotification(ownerID, subscriptionID, subscriberID uint, subscriberName string) error {
	data := models.NotificationData{
		RideID:     subscriptionID,
		UserID:     subscriberID,
		UserName:   subscriberName,
		ActionType: "unsubscribe",
	}
	return n.createAndSendNotification(ownerID, "subscription_leave", "Subscriber Left",
		fmt.Sprintf("%s has unsubscribed from your ride", subscriberName), data)
}

func (n *NotificationSvc) CreateSubscriptionDeletedNotification(subscriberID, subscriptionID, ownerID uint) error {
	var subscription models.RideSubscription
	message := "A ride subscription has been cancelled by the driver"
	if err := n.db.First(&subscription, subscriptionID).Error; err == nil {
		message = fmt.Sprintf("The ride subscription from %s to %s has been cancelled",
			subscription.FromLocation, subscription.ToLocation)
	}

	data := models.NotificationData{
		RideID:     subscriptionID,
		UserID:     ownerID,
		UserName:   "Driver",
		ActionType: "deleted",
	}
	return n.createAndSendNotification(subscriberID, "subscription_deleted", "Subscription Cancelled", message, data)
}

func (n *NotificationSvc) CreateSubscriptionRideNotification(subscriberID, subscriptionID, driverID uint, departureTime time.Time) error {
	var subscription models.RideSubscription
	var driverName string = "Driver"

	if err := n.db.Preload("User").First(&subscription, subscriptionID).Error; err == nil {
		driverName = subscription.User.FullName
	}

	timeStr := departureTime.Format("3:04 PM")
	message := fmt.Sprintf("Your subscribed ride from %s to %s departs at %s today",
		subscription.FromLocation, subscription.ToLocation, timeStr)

	data := models.NotificationData{
		RideID:     subscriptionID,
		UserID:     driverID,
		UserName:   driverName,
		ActionType: "ride_reminder",
	}
	return n.createAndSendNotification(subscriberID, "subscription_ride_reminder", "Ride Reminder", message, data)
}

func (n *NotificationSvc) CreateSubscriptionUpdatedNotification(subscriptionID, ownerID uint) error {
	var subscription models.RideSubscription
	if err := n.db.First(&subscription, subscriptionID).Error; err != nil {
		return err
	}

	var subscribers []models.SubscriptionSubscriber
	if err := n.db.Where("subscription_id = ? AND status = ?", subscriptionID, "active").Find(&subscribers).Error; err != nil {
		return err
	}

	for _, subscriber := range subscribers {
		data := models.NotificationData{
			RideID:     subscriptionID,
			UserID:     ownerID,
			UserName:   "Driver",
			ActionType: "updated",
		}
		message := fmt.Sprintf("The ride subscription from %s to %s has been updated",
			subscription.FromLocation, subscription.ToLocation)

		if err := n.createAndSendNotification(subscriber.SubscriberID, "subscription_updated",
			"Subscription Updated", message, data); err != nil {
			log.Printf("Failed to create subscription updated notification: %v", err)
		}
	}
	return nil
}

func (n *NotificationSvc) CreateChatNotification(recipientID, rideID, senderID uint, senderName string) error {
	return n.createChatNotification(recipientID, rideID, senderID, senderName, "ride")
}

func (n *NotificationSvc) CreateSubscriptionChatNotification(recipientID, subscriptionID, senderID uint, senderName string) error {
	return n.createChatNotification(recipientID, subscriptionID, senderID, senderName, "subscription")
}

func (n *NotificationSvc) createChatNotification(recipientID, rideID, senderID uint, senderName, kind string) error {
	dataMap := map[string]interface{}{
		"conversation_kind": kind,
		"ride_id":           rideID,
		"sender_id":         senderID,
		"sender_name":       senderName,
	}

	return n.createAndSendNotification(recipientID, "chat_message", "New Chat Message",
		fmt.Sprintf("%s sent you a message in ride #%d", senderName, rideID), dataMap)
}

var _ NotificationSvcInterface = (*NotificationSvc)(nil)
