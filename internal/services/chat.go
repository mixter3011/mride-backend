package services

import (
	"errors"
	"fmt"
	"log"
	"mride-backend/internal/models"
	"time"

	"gorm.io/gorm"
)

type ChatSvc struct {
	db              *gorm.DB
	webSocketSvc    WebSocketInterface
	notificationSvc NotificationSvcInterface
}

func NewChatSvc(db *gorm.DB, webSocketSvc WebSocketInterface, notificationSvc NotificationSvcInterface) *ChatSvc {
	if err := db.AutoMigrate(&models.RideChat{}, &models.ChatReadStatus{}); err != nil {
		log.Printf("Failed to auto-migrate chat models: %v", err)
	}

	return &ChatSvc{
		db:              db,
		webSocketSvc:    webSocketSvc,
		notificationSvc: notificationSvc,
	}
}

func (c *ChatSvc) SendChatMessage(userID, rideID uint, message string) (*models.ChatMessageResp, error) {
	if !c.isUserPartOfRide(userID, rideID) {
		return nil, fmt.Errorf("you are not part of this ride")
	}

	var ride models.Ride
	if err := c.db.First(&ride, rideID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("ride not found")
		}
		return nil, err
	}

	if ride.Status != "active" && ride.Status != "started" {
		return nil, fmt.Errorf("chat is only available for active rides")
	}

	var passengerCount int64
	c.db.Model(&models.RidePassenger{}).
		Where("ride_id = ? AND status = ?", rideID, "active").
		Count(&passengerCount)

	if passengerCount == 0 && ride.UserID == userID {
		return nil, fmt.Errorf("cannot chat when there are no passengers in the ride")
	}

	chatMessage := models.RideChat{
		RideID:   rideID,
		SenderID: userID,
		Message:  message,
	}

	if err := c.db.Create(&chatMessage).Error; err != nil {
		return nil, err
	}

	c.updateReadStatus(userID, rideID, chatMessage.ID)

	var sender models.User
	if err := c.db.First(&sender, userID).Error; err != nil {
		return nil, err
	}

	resp := &models.ChatMessageResp{
		ID:        chatMessage.ID,
		RideID:    chatMessage.RideID,
		SenderID:  chatMessage.SenderID,
		Message:   chatMessage.Message,
		CreatedAt: chatMessage.CreatedAt,
		IsMine:    true,
		IsRead:    false,
		Sender: models.ChatSender{
			ID:        sender.ID,
			FullName:  sender.FullName,
			AvatarURL: sender.AvatarURL,
		},
	}

	c.broadcastChatMessage(rideID, userID, *resp)
	publishChatUnread(c.db, c.webSocketSvc, userID, rideID, "ride")

	return resp, nil
}

func (c *ChatSvc) GetChatHistory(userID, rideID uint, limit, offset int) (*models.GetChatHistoryResp, error) {
	if !c.isUserPartOfRide(userID, rideID) {
		return nil, fmt.Errorf("you are not part of this ride")
	}

	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}

	var chatMessages []models.RideChat
	err := c.db.Preload("Sender").
		Where("ride_id = ?", rideID).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&chatMessages).Error

	if err != nil {
		return nil, err
	}

	otherUserID := c.getOtherUserID(userID, rideID)
	var readStatus models.ChatReadStatus
	c.db.Where("ride_id = ? AND user_id = ?", rideID, otherUserID).First(&readStatus)

	messages := make([]models.ChatMessageResp, len(chatMessages))
	for i, msg := range chatMessages {
		isRead := msg.SenderID == userID || msg.ID <= readStatus.LastReadMessageID

		messages[i] = models.ChatMessageResp{
			ID:        msg.ID,
			RideID:    msg.RideID,
			SenderID:  msg.SenderID,
			Message:   msg.Message,
			CreatedAt: msg.CreatedAt,
			IsMine:    msg.SenderID == userID,
			IsRead:    isRead,
			Sender: models.ChatSender{
				ID:        msg.Sender.ID,
				FullName:  msg.Sender.FullName,
				AvatarURL: msg.Sender.AvatarURL,
			},
		}
	}

	for i := len(messages)/2 - 1; i >= 0; i-- {
		opp := len(messages) - 1 - i
		messages[i], messages[opp] = messages[opp], messages[i]
	}

	return &models.GetChatHistoryResp{
		Messages: messages,
		Count:    len(messages),
	}, nil
}

func (c *ChatSvc) MarkChatAsRead(userID, rideID uint) error {
	if !c.isUserPartOfRide(userID, rideID) {
		return fmt.Errorf("you are not part of this ride")
	}

	var lastMessage models.RideChat
	err := c.db.Where("ride_id = ?", rideID).Order("id DESC").First(&lastMessage).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}

	c.updateReadStatus(userID, rideID, lastMessage.ID)

	publishChatUnread(c.db, c.webSocketSvc, userID, rideID, "ride")

	return nil
}

func (c *ChatSvc) updateReadStatus(userID, rideID, messageID uint) {
	var readStatus models.ChatReadStatus
	err := c.db.Where("ride_id = ? AND user_id = ?", rideID, userID).First(&readStatus).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		readStatus = models.ChatReadStatus{
			RideID:            rideID,
			UserID:            userID,
			LastReadMessageID: messageID,
		}
		c.db.Create(&readStatus)
	} else if err == nil && messageID > readStatus.LastReadMessageID {
		c.db.Model(&readStatus).Where("last_read_message_id < ?", messageID).Update("last_read_message_id", messageID)
	}
}

func (c *ChatSvc) getOtherUserID(userID, rideID uint) uint {
	var ride models.Ride
	c.db.First(&ride, rideID)

	if ride.UserID == userID {
		var passenger models.RidePassenger
		c.db.Where("ride_id = ? AND status = ?", rideID, "active").First(&passenger)
		return passenger.PassengerID
	}

	return ride.UserID
}

func (c *ChatSvc) GetActiveRidesWithChats(userID uint) ([]models.ChatRoomInfo, error) {
	var chatRooms []models.ChatRoomInfo

	var createdRides []models.Ride
	if err := c.db.Where("user_id = ? AND status IN ?", userID, []string{"active", "started"}).
		Find(&createdRides).Error; err != nil {
		return nil, err
	}

	for _, ride := range createdRides {
		chatRoom := c.buildChatRoomInfo(userID, ride, true)
		if chatRoom != nil {
			chatRooms = append(chatRooms, *chatRoom)
		}
	}

	var passengerRides []models.RidePassenger
	if err := c.db.Preload("Ride").Preload("Ride.User").
		Where("passenger_id = ? AND status = ?", userID, "active").
		Find(&passengerRides).Error; err != nil {
		return nil, err
	}

	for _, pr := range passengerRides {
		if pr.Ride.Status != "active" && pr.Ride.Status != "started" {
			continue
		}

		chatRoom := c.buildChatRoomInfo(userID, pr.Ride, false)
		if chatRoom != nil {
			chatRooms = append(chatRooms, *chatRoom)
		}
	}

	return chatRooms, nil
}

func (c *ChatSvc) GetExpiredRidesWithChats(userID uint) ([]models.ChatRoomInfo, error) {
	var chatRooms []models.ChatRoomInfo

	var createdRides []models.Ride
	if err := c.db.Where("user_id = ? AND status IN ?", userID, []string{"expired", "completed"}).
		Find(&createdRides).Error; err != nil {
		return nil, err
	}

	for _, ride := range createdRides {
		chatRoom := c.buildChatRoomInfo(userID, ride, true)
		if chatRoom != nil {
			chatRooms = append(chatRooms, *chatRoom)
		}
	}

	var passengerRides []models.RidePassenger
	if err := c.db.Preload("Ride").Preload("Ride.User").
		Where("passenger_id = ? AND status IN ?", userID, []string{"active", "completed"}).
		Find(&passengerRides).Error; err != nil {
		return nil, err
	}

	for _, pr := range passengerRides {
		if pr.Ride.Status != "expired" && pr.Ride.Status != "completed" {
			continue
		}

		chatRoom := c.buildChatRoomInfo(userID, pr.Ride, false)
		if chatRoom != nil {
			chatRooms = append(chatRooms, *chatRoom)
		}
	}

	return chatRooms, nil
}

func (c *ChatSvc) buildChatRoomInfo(userID uint, ride models.Ride, isDriver bool) *models.ChatRoomInfo {
	var messageCount int64
	c.db.Model(&models.RideChat{}).Where("ride_id = ?", ride.ID).Count(&messageCount)

	var otherUserID uint
	var otherUserName string
	var otherUserAvatarURL *string

	if isDriver {
		var targetPassenger models.RidePassenger
		err := c.db.Preload("Passenger").
			Where("ride_id = ? AND status = ?", ride.ID, "active").
			First(&targetPassenger).Error

		if err != nil {
			return nil
		}

		otherUserID = targetPassenger.PassengerID
		otherUserName = targetPassenger.Passenger.FullName
		otherUserAvatarURL = targetPassenger.Passenger.AvatarURL
	} else {
		if ride.User.ID == 0 {
			c.db.Preload("User").First(&ride, ride.ID)
		}
		otherUserID = ride.UserID
		otherUserName = ride.User.FullName
		otherUserAvatarURL = ride.User.AvatarURL
	}

	var lastMessage string
	var lastMessageTime time.Time
	var lastMessageRead bool
	var unreadCount int64

	if messageCount == 0 {

		lastMessage = "No messages yet"
		lastMessageTime = ride.CreatedAt
		lastMessageRead = true
		unreadCount = 0
	} else {

		var lastMsg models.RideChat
		c.db.Where("ride_id = ?", ride.ID).Order("created_at DESC").First(&lastMsg)

		lastMessage = lastMsg.Message
		lastMessageTime = lastMsg.CreatedAt

		var readStatus models.ChatReadStatus
		c.db.Where("ride_id = ? AND user_id = ?", ride.ID, userID).First(&readStatus)

		lastMessageRead = lastMsg.SenderID == userID || lastMsg.ID <= readStatus.LastReadMessageID

		unreadCount, _ = countChatUnread(c.db, userID, ride.ID, "ride")
	}

	return &models.ChatRoomInfo{
		RideID:          ride.ID,
		OtherUserID:     otherUserID,
		OtherUserName:   otherUserName,
		AvatarURL:       otherUserAvatarURL,
		LastMessage:     lastMessage,
		LastMessageTime: lastMessageTime,
		LastMessageRead: lastMessageRead,
		UnreadCount:     int(unreadCount),
		RideStatus:      ride.Status,
		FromLocation:    ride.FromLocation,
		ToLocation:      ride.ToLocation,
		DepartureTime:   ride.DepartureTime,
		IsDriver:        isDriver,
	}
}

func (c *ChatSvc) isUserPartOfRide(userID, rideID uint) bool {
	var ride models.Ride
	if err := c.db.First(&ride, rideID).Error; err != nil {
		return false
	}

	if ride.UserID == userID {
		return true
	}

	var passenger models.RidePassenger
	status := []string{"active"}
	if ride.Status == "completed" || ride.Status == "expired" {
		status = append(status, "completed")
	}
	err := c.db.Where("ride_id = ? AND passenger_id = ? AND status IN ?", rideID, userID, status).First(&passenger).Error

	return err == nil
}

func (c *ChatSvc) broadcastChatMessage(rideID, senderID uint, message models.ChatMessageResp) {
	participants := c.getRideParticipants(rideID)

	wsMessage := WSMessage{
		Type:    "chat_message",
		Title:   "New Chat Message",
		Message: fmt.Sprintf("New message in ride #%d", rideID),
		Data:    message,
	}
	wsMessage.typedChat = typedChatEvent("ride", rideID, message)

	for _, participantID := range participants {
		if participantID != senderID {
			if c.webSocketSvc != nil {
				if err := c.webSocketSvc.SendToUser(int(participantID), wsMessage); err != nil {
					log.Printf("Failed to send chat message via WebSocket to user %d: %v", participantID, err)
				}
				publishChatUnread(c.db, c.webSocketSvc, participantID, rideID, "ride")
			}

			if c.notificationSvc != nil {
				if err := c.notificationSvc.CreateChatNotification(participantID, rideID, senderID, message.Sender.FullName); err != nil {
					log.Printf("Failed to create chat notification for user %d: %v", participantID, err)
				}
			}
		}
	}
}

func typedChatEvent(kind string, chatID uint, message models.ChatMessageResp) *WSMessage {
	message.CreatedAt = message.CreatedAt.UTC()
	message.IsMine = false
	return &WSMessage{
		Type: "chat_message",
		Data: map[string]any{"chat_kind": kind, "chat_id": chatID, "message": message},
	}
}

func publishChatUnread(db *gorm.DB, ws WebSocketInterface, userID, chatID uint, kind string) {
	hub, ok := ws.(*WebSocketSvc)
	if !ok || !hub.hasTypedChatSocket(int(userID)) {
		return
	}
	unread, err := countChatUnread(db, userID, chatID, kind)
	if err != nil {
		log.Printf("Failed to count unread chat messages for user %d: %v", userID, err)
		return
	}
	_ = hub.SendToUser(int(userID), WSMessage{
		Type: "unread_counts", typedChatOnly: true,
		Data: map[string]any{"chat_kind": kind, "chat_id": chatID, "chat_unread": unread},
	})
}

func countChatUnread(db *gorm.DB, userID, chatID uint, kind string) (int64, error) {
	var messages, readStatus any = &models.RideChat{}, &models.ChatReadStatus{}
	chatColumn := "ride_id"
	if kind == "subscription" {
		messages, readStatus = &models.SubscriptionChat{}, &models.SubscriptionChatReadStatus{}
		chatColumn = "subscription_id"
	}
	lastRead := db.Model(readStatus).Select("COALESCE(MAX(last_read_message_id), 0)").
		Where(chatColumn+" = ? AND user_id = ?", chatID, userID)
	var unread int64
	err := db.Model(messages).Where(chatColumn+" = ? AND sender_id <> ? AND id > (?)",
		chatID, userID, lastRead).Count(&unread).Error
	return unread, err
}

func (c *ChatSvc) getRideParticipants(rideID uint) []uint {
	var participants []uint

	var ride models.Ride
	if err := c.db.Select("user_id").First(&ride, rideID).Error; err == nil {
		participants = append(participants, ride.UserID)
	}

	var passengers []models.RidePassenger
	if err := c.db.Select("passenger_id").
		Where("ride_id = ? AND status = ?", rideID, "active").
		Find(&passengers).Error; err == nil {
		for _, passenger := range passengers {
			participants = append(participants, passenger.PassengerID)
		}
	}

	return participants
}

func (c *ChatSvc) DeleteChatHistory(rideID uint) error {
	c.db.Where("ride_id = ?", rideID).Delete(&models.ChatReadStatus{})
	return c.db.Where("ride_id = ?", rideID).Delete(&models.RideChat{}).Error
}

func (c *ChatSvc) GetUnreadChatCount(userID uint) (int, error) {
	return 0, nil
}

func (c *ChatSvc) HasChatMessages(rideID uint) (bool, error) {
	var count int64
	err := c.db.Model(&models.RideChat{}).Where("ride_id = ?", rideID).Count(&count).Error
	return count > 0, err
}

func (c *ChatSvc) GetRidesWithChats(userID uint) ([]uint, error) {
	chatRooms, err := c.GetActiveRidesWithChats(userID)
	if err != nil {
		return nil, err
	}

	rideIDs := make([]uint, len(chatRooms))
	for i, room := range chatRooms {
		rideIDs[i] = room.RideID
	}
	return rideIDs, nil
}

func (c *ChatSvc) GetFirstMessageSender(rideID uint) (*models.User, error) {
	var firstChat models.RideChat
	err := c.db.Where("ride_id = ?", rideID).
		Order("created_at ASC").
		First(&firstChat).Error

	if err != nil {
		return nil, err
	}

	var sender models.User
	err = c.db.First(&sender, firstChat.SenderID).Error
	return &sender, err
}

func (c *ChatSvc) CanSendMessage(userID, rideID uint) (bool, string) {
	var ride models.Ride
	if err := c.db.First(&ride, rideID).Error; err != nil {
		return false, "Ride not found"
	}

	if ride.Status != "active" && ride.Status != "started" {
		return false, "Cannot send messages to expired or completed rides"
	}

	if !c.isUserPartOfRide(userID, rideID) {
		return false, "You are not part of this ride"
	}

	if ride.UserID == userID {
		var passengerCount int64
		c.db.Model(&models.RidePassenger{}).
			Where("ride_id = ? AND status = ?", rideID, "active").
			Count(&passengerCount)

		if passengerCount == 0 {
			return false, "Cannot chat when there are no passengers"
		}
	}

	return true, ""
}
