package handlers

import (
	"net/http"
	"strconv"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type WebSocketHandler struct {
	webSocketSvc *services.WebSocketSvc
	jwtSvc       *services.JWTSvc
}

func NewWebSocketHandler(webSocketSvc *services.WebSocketSvc, jwtSvc *services.JWTSvc) *WebSocketHandler {
	return &WebSocketHandler{
		webSocketSvc: webSocketSvc,
		jwtSvc:       jwtSvc,
	}
}

func (h *WebSocketHandler) HandleWebSocket(c *gin.Context) {

	userIDInterface, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User ID not found in context")
		return
	}

	userID, ok := userIDInterface.(int)
	if !ok {
		utils.ErrJSON(c, http.StatusUnauthorized, "Invalid user ID format")
		return
	}

	h.webSocketSvc.HandleConnection(c.Writer, c.Request, userID, c.ClientIP(), c.GetTime("access_token_expires_at"))
}

func (h *WebSocketHandler) GetOnlineUsers(c *gin.Context) {
	users := h.webSocketSvc.GetOnlineUsers()
	utils.SuccJSON(c, "Online users retrieved successfully", map[string]interface{}{
		"online_users": users,
		"count":        len(users),
	})
}

func (h *WebSocketHandler) GetOnlineUsersFromDB(c *gin.Context) {
	connections, err := h.webSocketSvc.GetOnlineUsersFromDB()
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to retrieve online users from database")
		return
	}

	utils.SuccJSON(c, "Online users retrieved from database", map[string]interface{}{
		"connections": connections,
		"count":       len(connections),
	})
}

func (h *WebSocketHandler) GetUserConnectionHistory(c *gin.Context) {
	caller := c.GetInt("user_id")
	if caller <= 0 {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	userIDStr := c.Param("user_id")
	userID, err := strconv.Atoi(userIDStr)
	if err != nil || userID <= 0 {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid user ID")
		return
	}
	if userID != caller {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "connection_history_not_found", "message": "Connection history not found"}})
		return
	}

	limitStr := c.DefaultQuery("limit", "10")
	limit, err := strconv.Atoi(limitStr)
	if err != nil {
		limit = 10
	}

	history, err := h.webSocketSvc.GetUserConnectionHistory(userID, limit)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to retrieve connection history")
		return
	}

	utils.SuccJSON(c, "Connection history retrieved successfully", map[string]interface{}{
		"history": history,
		"count":   len(history),
	})
}

func (h *WebSocketHandler) GetConnectionStats(c *gin.Context) {
	stats, err := h.webSocketSvc.GetConnectionStats()
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to retrieve connection statistics")
		return
	}

	utils.SuccJSON(c, "Connection statistics retrieved successfully", stats)
}

func (h *WebSocketHandler) CleanupStaleConnections(c *gin.Context) {
	err := h.webSocketSvc.CleanupStaleConnections()
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to cleanup stale connections")
		return
	}

	utils.SuccJSON(c, "Stale connections cleaned up successfully", nil)
}
