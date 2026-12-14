package services

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type UserConnection struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID      int       `gorm:"not null;index" json:"user_id"`
	IP          string    `gorm:"size:45" json:"ip"`
	ConnectedAt time.Time `gorm:"not null" json:"connected_at"`
	LastPong    time.Time `gorm:"not null" json:"last_pong"`
	IsActive    bool      `gorm:"default:true;index" json:"is_active"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (UserConnection) TableName() string {
	return "user_connections"
}

type ConnectionLog struct {
	ID             uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID         int        `gorm:"not null;index" json:"user_id"`
	IP             string     `gorm:"size:45" json:"ip"`
	ConnectedAt    time.Time  `gorm:"not null" json:"connected_at"`
	DisconnectedAt *time.Time `json:"disconnected_at"`
	Duration       *int64     `json:"duration"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (ConnectionLog) TableName() string {
	return "connection_logs"
}

type WebSocketSvc struct {
	db             *gorm.DB
	clients        map[int]map[*Client]struct{}
	clientsMux     sync.RWMutex
	draining       atomic.Bool
	upgrader       websocket.Upgrader
	rateLimiter    map[string]time.Time
	rateLimiterMux sync.RWMutex
}

type Client struct {
	conn         *websocket.Conn
	userID       int
	connectionID uint
	logID        uint
	send         chan WSMessage
	resync       chan struct{}
	resyncOnce   sync.Once
	typedChat    bool
	ctx          context.Context
	cancel       context.CancelFunc
	lastPong     time.Time
	ip           string
	connectedAt  time.Time
	expiresAt    time.Time
}

type WSMessage struct {
	Type          string      `json:"type"`
	Title         string      `json:"title,omitempty"`
	Message       string      `json:"message,omitempty"`
	Data          interface{} `json:"data,omitempty"`
	typedChat     *WSMessage
	typedChatOnly bool
}

const (
	writeWait         = 10 * time.Second
	pongWait          = 60 * time.Second
	pingPeriod        = (pongWait * 9) / 10
	maxMessageSize    = 512
	sendQueueSize     = 256
	rateLimit         = 5 * time.Second
	closeTokenExpired = 4401
)

func NewWebSocketSvc(db *gorm.DB) *WebSocketSvc {
	if err := db.AutoMigrate(&UserConnection{}, &ConnectionLog{}); err != nil {
		log.Printf("Failed to auto-migrate websocket models: %v", err)
	}

	if !db.Migrator().HasTable(&UserConnection{}) {
		log.Fatal("user_connections table was not created")
	}
	if !db.Migrator().HasTable(&ConnectionLog{}) {
		log.Fatal("connection_logs table was not created")
	}

	log.Println("WebSocket tables verified successfully")

	return &WebSocketSvc{
		db:          db,
		clients:     make(map[int]map[*Client]struct{}),
		rateLimiter: make(map[string]time.Time),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				allowedOrigins := []string{
					"https://mride.saby.to",
				}

				for _, allowed := range allowedOrigins {
					if origin == allowed {
						return true
					}
				}

				return strings.Contains(origin, "localhost") ||
					strings.Contains(origin, "127.0.0.1") ||
					origin == ""
			},
			ReadBufferSize:   1024,
			WriteBufferSize:  1024,
			HandshakeTimeout: 10 * time.Second,
			Subprotocols:     []string{"access_token"},
		},
	}
}

func (ws *WebSocketSvc) HandleConnection(w http.ResponseWriter, r *http.Request, userID int, clientIP string, expiresAt time.Time) {
	if ws.draining.Load() {
		http.Error(w, "Server is shutting down", http.StatusServiceUnavailable)
		return
	}
	log.Printf("[DEBUG] WebSocket connection attempt from user %d, IP %s", userID, clientIP)

	if !ws.checkRateLimit(clientIP) {
		log.Printf("[DEBUG] Rate limit exceeded for IP %s", clientIP)
		http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	conn, err := ws.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[ERROR] WebSocket upgrade failed for user %d: %v", userID, err)
		return
	}
	log.Printf("[DEBUG] WebSocket upgrade successful for user %d", userID)

	ws.clientsMux.Lock()
	defer ws.clientsMux.Unlock()
	if ws.draining.Load() {
		closeForShutdown(conn, time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	now := time.Now()
	var userConn UserConnection
	// Keep one presence row per user and record each socket in connection_logs.
	err = ws.db.Where(&UserConnection{UserID: userID}).Assign(UserConnection{
		IP:          clientIP,
		ConnectedAt: now,
		LastPong:    now,
		IsActive:    true,
	}).FirstOrCreate(&userConn).Error

	if err != nil {
		log.Printf("[ERROR] Failed to create/update user connection for user %d: %v", userID, err)
		conn.Close()
		return
	}

	connectionID := userConn.ID

	log.Printf("[DEBUG] Created/updated user connection with ID: %d for user %d", connectionID, userID)

	connLog := ConnectionLog{
		UserID:      userID,
		IP:          clientIP,
		ConnectedAt: now,
	}
	if err := ws.db.Create(&connLog).Error; err != nil {
		log.Printf("[ERROR] Failed to create connection log for user %d: %v", userID, err)
	} else {
		log.Printf("[DEBUG] Created connection log for user %d", userID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	client := &Client{
		conn:         conn,
		userID:       userID,
		connectionID: connectionID,
		logID:        connLog.ID,
		send:         make(chan WSMessage, sendQueueSize),
		resync:       make(chan struct{}),
		typedChat:    r.URL.Query().Get("events") == "v2",
		ctx:          ctx,
		cancel:       cancel,
		lastPong:     now,
		ip:           clientIP,
		connectedAt:  now,
		expiresAt:    expiresAt,
	}

	log.Printf("[INFO] User %d connected via WebSocket from IP %s", userID, clientIP)

	client.send <- WSMessage{
		Type:    "connected",
		Message: "WebSocket connection established",
		Data: map[string]interface{}{
			"user_id":       userID,
			"connection_id": connectionID,
			"connected_at":  now,
		},
	}

	if ws.clients[userID] == nil {
		ws.clients[userID] = make(map[*Client]struct{})
	}
	ws.clients[userID][client] = struct{}{}

	go client.writePump(ws)
	go client.readPump(ws)
	log.Printf("[DEBUG] Started goroutines for user %d", userID)
}

func (ws *WebSocketSvc) checkRateLimit(clientIP string) bool {
	ws.rateLimiterMux.Lock()
	defer ws.rateLimiterMux.Unlock()

	lastConnection, exists := ws.rateLimiter[clientIP]
	if exists && time.Since(lastConnection) < rateLimit {
		return false
	}

	ws.rateLimiter[clientIP] = time.Now()

	for ip, lastTime := range ws.rateLimiter {
		if time.Since(lastTime) > rateLimit*10 {
			delete(ws.rateLimiter, ip)
		}
	}

	return true
}

func (c *Client) cleanup(ctx context.Context, ws *WebSocketSvc, lastConnection bool) {
	log.Printf("[DEBUG] Starting cleanup for user %d", c.userID)

	c.cancel()
	log.Printf("[DEBUG] Context cancelled for user %d", c.userID)

	if c.conn != nil {
		if err := c.conn.Close(); err != nil {
			log.Printf("[ERROR] Failed to close WebSocket connection for user %d: %v", c.userID, err)
		} else {
			log.Printf("[DEBUG] WebSocket connection closed for user %d", c.userID)
		}
	}

	disconnectedAt := time.Now()
	duration := int64(disconnectedAt.Sub(c.connectedAt).Seconds())
	log.Printf("[DEBUG] Calculated session duration for user %d: %d seconds", c.userID, duration)

	db := ws.db.WithContext(ctx)
	if lastConnection {
		if err := db.Model(&UserConnection{}).Where("id = ?", c.connectionID).Update("is_active", false).Error; err != nil {
			log.Printf("[ERROR] Failed to update UserConnection for user %d: %v", c.userID, err)
		}
	}
	if c.logID != 0 {
		err := db.Model(&ConnectionLog{}).Where("id = ?", c.logID).
			Updates(map[string]interface{}{"disconnected_at": disconnectedAt, "duration": duration}).Error
		if err != nil {
			log.Printf("[ERROR] Failed to update ConnectionLog for user %d: %v", c.userID, err)
		}
	}

	log.Printf("[DEBUG] Cleanup completed for user %d", c.userID)
}

func (c *Client) readPump(ws *WebSocketSvc) {
	log.Printf("[DEBUG] Starting readPump for user %d", c.userID)
	defer func() {
		log.Printf("[DEBUG] readPump ending for user %d", c.userID)
		ws.removeClient(c)
	}()

	c.conn.SetReadLimit(maxMessageSize)
	if err := c.conn.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
		log.Printf("[ERROR] Failed to set read deadline for user %d: %v", c.userID, err)
		return
	}
	log.Printf("[DEBUG] Read deadline set for user %d", c.userID)

	c.conn.SetPongHandler(func(string) error {
		log.Printf("[DEBUG] Received pong from user %d", c.userID)
		ws.clientsMux.Lock()
		defer ws.clientsMux.Unlock()
		if _, connected := ws.clients[c.userID][c]; !connected {
			return context.Canceled
		}
		c.lastPong = time.Now()
		if err := c.conn.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
			log.Printf("[ERROR] Failed to set read deadline in pong handler for user %d: %v", c.userID, err)
			return err
		}

		ws.db.Model(&UserConnection{}).Where("id = ?", c.connectionID).
			Update("last_pong", c.lastPong)

		return nil
	})

	for {
		select {
		case <-c.ctx.Done():
			log.Printf("[DEBUG] Context done in readPump for user %d", c.userID)
			return
		default:
			_, message, err := c.conn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					log.Printf("[ERROR] WebSocket error for user %d: %v", c.userID, err)
				} else {
					log.Printf("[DEBUG] WebSocket closed normally for user %d: %v", c.userID, err)
				}
				return
			}

			log.Printf("[INFO] WebSocket message received from user %d (%d bytes)", c.userID, len(message))
		}
	}
}

func (c *Client) writePump(ws *WebSocketSvc) {
	log.Printf("[DEBUG] Starting writePump for user %d", c.userID)
	ticker := time.NewTicker(pingPeriod)
	var expiry <-chan time.Time
	if !c.expiresAt.IsZero() {
		timer := time.NewTimer(time.Until(c.expiresAt))
		defer timer.Stop()
		expiry = timer.C
	}
	defer func() {
		log.Printf("[DEBUG] writePump ending for user %d", c.userID)
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case <-c.ctx.Done():
			log.Printf("[DEBUG] Context done in writePump for user %d", c.userID)
			return
		case <-expiry:
			_ = c.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(closeTokenExpired, "access token expired"), time.Now().Add(writeWait))
			return
		case <-c.resync:
			_ = c.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "resync required"), time.Now().Add(writeWait))
			return
		case message, ok := <-c.send:
			if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
				log.Printf("[ERROR] Failed to set write deadline for user %d: %v", c.userID, err)
				return
			}
			if !ok {
				log.Printf("[DEBUG] Send channel closed, sending close message for user %d", c.userID)
				if err := c.conn.WriteMessage(websocket.CloseMessage, []byte{}); err != nil {
					log.Printf("[ERROR] Failed to write close message for user %d: %v", c.userID, err)
				}
				return
			}

			messageJSON, err := json.Marshal(message)
			if err != nil {
				log.Printf("[ERROR] Failed to marshal message for user %d: %v", c.userID, err)
				continue
			}

			if err := c.conn.WriteMessage(websocket.TextMessage, messageJSON); err != nil {
				log.Printf("[ERROR] Failed to write message to user %d: %v", c.userID, err)
				return
			}
			log.Printf("[DEBUG] Successfully sent message to user %d: %s", c.userID, message.Type)

		case <-ticker.C:
			if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
				log.Printf("[ERROR] Failed to set write deadline for ping to user %d: %v", c.userID, err)
				return
			}
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				log.Printf("[ERROR] Failed to send ping to user %d: %v", c.userID, err)
				return
			}
			log.Printf("[DEBUG] Sent ping to user %d", c.userID)
		}
	}
}

// DisconnectUser closes all active connections after committed account deletion.
func (ws *WebSocketSvc) DisconnectUser(userID int) {
	ws.clientsMux.Lock()
	defer ws.clientsMux.Unlock()
	for client := range ws.clients[userID] {
		ws.removeClientLocked(context.Background(), client)
	}
}

func (ws *WebSocketSvc) removeClient(client *Client) {
	ws.clientsMux.Lock()
	defer ws.clientsMux.Unlock()

	ws.removeClientLocked(context.Background(), client)
}

func (ws *WebSocketSvc) removeClientLocked(ctx context.Context, client *Client) {
	connections := ws.clients[client.userID]
	if _, connected := connections[client]; !connected {
		return
	}
	delete(connections, client)
	lastConnection := len(connections) == 0
	if lastConnection {
		delete(ws.clients, client.userID)
	}
	client.cleanup(ctx, ws, lastConnection)
}

func (ws *WebSocketSvc) SendToUser(userID int, message WSMessage) error {
	ws.clientsMux.RLock()
	defer ws.clientsMux.RUnlock()
	for client := range ws.clients[userID] {
		switch {
		case client.typedChat && message.typedChat != nil:
			client.enqueue(*message.typedChat)
		case client.typedChat || !message.typedChatOnly:
			client.enqueue(message)
		}
	}
	return nil
}

func (ws *WebSocketSvc) hasTypedChatSocket(userID int) bool {
	ws.clientsMux.RLock()
	defer ws.clientsMux.RUnlock()
	for client := range ws.clients[userID] {
		if client.typedChat {
			return true
		}
	}
	return false
}

func (c *Client) enqueue(message WSMessage) {
	select {
	case <-c.resync:
		return
	default:
	}
	select {
	case c.send <- message:
	default:
		c.requestResync()
	}
}

func (c *Client) requestResync() {
	c.resyncOnce.Do(func() { close(c.resync) })
}

func (ws *WebSocketSvc) IsUserOnline(userID int) bool {
	ws.clientsMux.RLock()
	defer ws.clientsMux.RUnlock()

	return hasRecentPong(ws.clients[userID])
}

func hasRecentPong(connections map[*Client]struct{}) bool {
	for client := range connections {
		if time.Since(client.lastPong) <= pongWait {
			return true
		}
	}
	return false
}

func (ws *WebSocketSvc) GetOnlineUsers() []int {
	ws.clientsMux.RLock()
	defer ws.clientsMux.RUnlock()

	users := make([]int, 0, len(ws.clients))
	for userID, connections := range ws.clients {
		if hasRecentPong(connections) {
			users = append(users, userID)
		}
	}
	return users
}

func (ws *WebSocketSvc) GetOnlineUsersFromDB() ([]UserConnection, error) {
	var connections []UserConnection
	cutoff := time.Now().Add(-pongWait)
	err := ws.db.Where("is_active = ? AND last_pong > ?", true, cutoff).Find(&connections).Error
	return connections, err
}

func (ws *WebSocketSvc) GetUserConnectionHistory(userID int, limit int) ([]ConnectionLog, error) {
	var logs []ConnectionLog
	err := ws.db.Where("user_id = ?", userID).
		Order("connected_at DESC").
		Limit(limit).
		Find(&logs).Error
	return logs, err
}

func (ws *WebSocketSvc) GetConnectionStats() (map[string]interface{}, error) {
	var totalConnections int64
	var activeConnections int64
	var avgDuration float64

	ws.db.Model(&ConnectionLog{}).Count(&totalConnections)

	ws.db.Model(&UserConnection{}).Where("is_active = ?", true).Count(&activeConnections)

	ws.db.Model(&ConnectionLog{}).
		Where("duration IS NOT NULL").
		Select("AVG(duration)").
		Scan(&avgDuration)

	return map[string]interface{}{
		"total_connections":  totalConnections,
		"active_connections": activeConnections,
		"average_duration":   avgDuration,
	}, nil
}

func (ws *WebSocketSvc) CleanupStaleConnections() error {
	result := ws.db.Model(&UserConnection{}).
		Where("is_active = ? AND last_pong < ?", true, time.Now().Add(-pongWait*2)).
		Update("is_active", false)

	if result.Error != nil {
		return result.Error
	}

	log.Printf("Cleaned up %d stale connections", result.RowsAffected)
	return nil
}

func (ws *WebSocketSvc) Shutdown() {
	ws.draining.Store(true)
	ws.clientsMux.Lock()
	defer ws.clientsMux.Unlock()

	deadline := time.Now().Add(time.Second)
	for _, connections := range ws.clients {
		for client := range connections {
			if client.conn != nil {
				closeForShutdown(client.conn, deadline)
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, connections := range ws.clients {
		for client := range connections {
			ws.removeClientLocked(ctx, client)
		}
	}

	log.Println("WebSocket service shutdown complete")
}

func closeForShutdown(conn *websocket.Conn, deadline time.Time) {
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server is shutting down"), deadline)
}

var _ WebSocketInterface = (*WebSocketSvc)(nil)
