package handlers

import (
	"errors"
	"net/http"
	"sync"

	"mride-backend/internal/middleware"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AccountHandler struct {
	auth     *services.AuthSvc
	deletion *services.AccountDeletion
	socket   interface{ DisconnectUser(int) }
	guards   [128]sync.RWMutex
}

func NewAccountHandler(auth *services.AuthSvc, deletion *services.AccountDeletion, socket interface{ DisconnectUser(int) }) *AccountHandler {
	return &AccountHandler{auth: auth, deletion: deletion, socket: socket}
}

// RequireActive holds a shared lock while authenticated work for an account
// is in flight. Deletion takes the exclusive lock and rechecks account state
// afterward, so requests queued during deletion cannot restore erased data.
func (h *AccountHandler) RequireActive(c *gin.Context) {
	id := c.GetInt("user_id")
	if id <= 0 {
		middleware.WriteAuthFailure(c, services.ErrTokenInvalid, "Invalid token")
		return
	}
	gate := &h.guards[id%len(h.guards)]
	if c.Request.Method == http.MethodDelete && c.FullPath() == "/me" {
		gate.Lock()
		defer gate.Unlock()
	} else {
		gate.RLock()
		defer gate.RUnlock()
	}
	err := h.auth.RequireActiveAccount(c.Request.Context(), uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = services.ErrTokenInvalid
	}
	if err != nil {
		middleware.WriteAuthFailure(c, err, "Invalid token")
		return
	}
	c.Next()
}

func (h *AccountHandler) Delete(c *gin.Context) {
	var req struct {
		Password string `json:"password" binding:"required"`
	}
	if !bindAuthJSON(c, &req) {
		return
	}
	id := c.GetInt("user_id")
	switch err := h.deletion.Delete(c.Request.Context(), uint(id), req.Password); {
	case errors.Is(err, services.ErrAccountPassword):
		accountError(c, http.StatusForbidden, "invalid_password", "The account password is incorrect.")
	case errors.Is(err, gorm.ErrRecordNotFound):
		middleware.WriteAuthFailure(c, services.ErrTokenInvalid, "Invalid token")
	case err != nil:
		accountError(c, http.StatusServiceUnavailable, "account_deletion_unavailable", "Account deletion is temporarily unavailable.")
	default:
		if h.socket != nil {
			h.socket.DisconnectUser(id)
		}
		c.Status(http.StatusNoContent)
	}
}

func (h *AccountHandler) GetPreferences(c *gin.Context) {
	prefs, err := h.auth.AccountPreferences(c.Request.Context(), uint(c.GetInt("user_id")))
	h.writePreferences(c, prefs, err)
}

func (h *AccountHandler) PutPreferences(c *gin.Context) {
	var update services.AccountPreferenceUpdate
	if !bindAuthJSON(c, &update) {
		return
	}
	prefs, err := h.auth.UpdateAccountPreferences(c.Request.Context(), uint(c.GetInt("user_id")), update)
	h.writePreferences(c, prefs, err)
}

func (h *AccountHandler) writePreferences(c *gin.Context, prefs services.AccountPreferences, err error) {
	switch {
	case errors.Is(err, services.ErrInvalidReminderLead):
		authValidationField(c, "reminder_lead_minutes", "Choose 10, 15, 30 or 60 minutes.")
	case err != nil:
		accountError(c, http.StatusServiceUnavailable, "preferences_unavailable", "Notification preferences are temporarily unavailable.")
	default:
		utils.SuccJSON(c, "Notification preferences retrieved", prefs)
	}
}

func accountError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
