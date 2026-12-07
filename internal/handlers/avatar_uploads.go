package handlers

import (
	"errors"
	"net/http"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

func NewAvatarUploadHandler(avatars *services.AvatarUploads) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var req struct {
			ContentType string `json:"content_type"`
			SizeBytes   int64  `json:"size_bytes"`
		}
		if c.ShouldBindJSON(&req) != nil {
			avatarUploadError(c, http.StatusBadRequest, "invalid_avatar_upload", "Provide the image content type and size")
			return
		}
		if avatars == nil {
			avatarUploadError(c, http.StatusServiceUnavailable, "avatar_upload_unavailable", "Avatar uploads are temporarily unavailable")
			return
		}
		authorization, err := avatars.Authorize(c.Request.Context(), c.GetInt("user_id"), req.ContentType, req.SizeBytes)
		switch {
		case errors.Is(err, services.ErrInvalidAvatarUpload):
			avatarUploadError(c, http.StatusBadRequest, "invalid_avatar_upload", err.Error())
		case errors.Is(err, services.ErrUploadNeedsVerification):
			avatarUploadError(c, http.StatusForbidden, "email_verification_required", err.Error())
		case errors.Is(err, services.ErrUploadRateLimited):
			avatarUploadError(c, http.StatusTooManyRequests, "avatar_upload_rate_limited", err.Error())
		case err != nil:
			avatarUploadError(c, http.StatusServiceUnavailable, "avatar_upload_unavailable", "Avatar uploads are temporarily unavailable")
		default:
			utils.SuccJSON(c, "Avatar upload authorized", authorization)
		}
	}
}

func avatarUploadError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
