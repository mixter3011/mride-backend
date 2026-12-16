package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

// RegisterDriverAdmin registers the private review routes only when enabled.
func RegisterDriverAdmin(protected *gin.RouterGroup, service *services.DriverAdmin, enabled bool, allowedIDs string) error {
	if !enabled {
		return nil
	}
	guard, err := NewDriverAdminGuard(allowedIDs)
	if err != nil {
		return err
	}
	group := protected.Group("/admin", guard)
	group.GET("/driver-documents", func(c *gin.Context) {
		var before uint64
		if raw, present := c.GetQuery("before"); present {
			var err error
			before, err = strconv.ParseUint(raw, 10, 63)
			if err != nil || before == 0 {
				driverDocumentError(c, http.StatusBadRequest, "invalid_driver_document_cursor", "Before must be a positive document ID")
				return
			}
		}
		status := c.Query("status")
		if status != "" && status != "needs_review" {
			driverDocumentError(c, http.StatusBadRequest, "invalid_driver_review_status", "Status must be needs_review")
			return
		}
		docs, err := service.List(c.Request.Context(), uint(before), status == "needs_review")
		if err != nil {
			writeDriverAdminError(c, err)
			return
		}
		utils.SuccJSON(c, "Driver documents retrieved", docs)
	})
	group.GET("/driver-documents/:id/image", func(c *gin.Context) {
		id, ok := driverAdminTargetID(c)
		if !ok {
			return
		}
		link, err := service.ReviewDownload(c.Request.Context(), id)
		if err != nil {
			writeDriverAdminError(c, err)
			return
		}
		utils.SuccJSON(c, "Driver document download authorized", link)
	})
	decision := func(approve bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := driverAdminTargetID(c)
			if !ok {
				return
			}
			var input struct {
				Expiry string `json:"expires_on"`
				Reason string `json:"reason_code"`
			}
			if c.Request.ContentLength != 0 && c.ShouldBindJSON(&input) != nil {
				driverDocumentError(c, http.StatusBadRequest, "invalid_driver_decision", "Provide a JSON decision with an optional reason code and expiry date")
				return
			}
			if err := service.Decide(c.Request.Context(), c.GetInt("user_id"), id, approve, input.Expiry, input.Reason); err != nil {
				writeDriverAdminError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	}
	group.POST("/driver-documents/:id/approve", decision(true))
	group.POST("/driver-documents/:id/reject", decision(false))
	group.DELETE("/users/:id/avatar", func(c *gin.Context) {
		id, ok := driverAdminTargetID(c)
		if !ok {
			return
		}
		if err := service.RemoveAvatar(c.Request.Context(), c.GetInt("user_id"), int(id)); err != nil {
			writeDriverAdminError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return nil
}

func NewDriverAdminGuard(allowedIDs string) (gin.HandlerFunc, error) {
	admins := make(map[int]bool)
	for _, raw := range strings.Split(allowedIDs, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || id <= 0 {
			return nil, errors.New("DRIVER_ADMIN_USER_IDS must contain comma-separated positive user IDs")
		}
		admins[id] = true
	}
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if !admins[c.GetInt("user_id")] {
			c.Abort()
			driverDocumentError(c, http.StatusForbidden, "driver_admin_required", "Driver review administrator access is required")
			return
		}
		c.Next()
	}, nil
}

func driverAdminTargetID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		driverDocumentError(c, http.StatusBadRequest, "invalid_driver_review_id", "ID must be a positive integer")
		return 0, false
	}
	return uint(id), true
}

func writeDriverAdminError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrDriverAdminTarget):
		driverDocumentError(c, http.StatusNotFound, "driver_review_target_not_found", err.Error())
	case errors.Is(err, services.ErrDriverAdminStale):
		driverDocumentError(c, http.StatusConflict, "driver_document_superseded", err.Error())
	case errors.Is(err, services.ErrDriverAdminExpiry):
		driverDocumentError(c, http.StatusBadRequest, "invalid_driver_expiry", err.Error())
	case errors.Is(err, services.ErrDriverAdminReason):
		driverDocumentError(c, http.StatusBadRequest, "invalid_driver_reason_code", err.Error())
	default:
		driverDocumentError(c, http.StatusServiceUnavailable, "driver_admin_unavailable", "Driver administration is temporarily unavailable")
	}
}
