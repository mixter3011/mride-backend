package handlers

import (
	"errors"
	"net/http"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func RequireAvatar(auth *services.AuthSvc, required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if required {
			hasAvatar, err := auth.HasPublishedAvatar(c.Request.Context(), c.GetInt("user_id"))
			if err != nil {
				c.Abort()
				avatarUploadError(c, http.StatusServiceUnavailable, "avatar_status_unavailable", "Could not check your profile photo")
				return
			}
			if !hasAvatar {
				c.Abort()
				avatarUploadError(c, http.StatusForbidden, "avatar_required", "Upload a profile photo to continue")
				return
			}
		}
		c.Next()
	}
}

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

func RegisterAvatarPublication(protected *gin.RouterGroup, publisher *services.AvatarPublisher) {
	protected.POST("/me/avatar/confirm", func(c *gin.Context) {
		var input struct {
			UploadID string `json:"upload_id"`
		}
		if c.ShouldBindJSON(&input) != nil {
			avatarUploadError(c, http.StatusBadRequest, "invalid_avatar_upload", "Provide an upload ID")
			return
		}
		uploadID, err := uuid.Parse(input.UploadID)
		if err != nil {
			avatarUploadError(c, http.StatusBadRequest, "invalid_avatar_upload", "Provide a valid upload ID")
			return
		}
		if publisher == nil {
			avatarUploadError(c, http.StatusServiceUnavailable, "avatar_upload_unavailable", "Avatar uploads are temporarily unavailable")
			return
		}
		url, err := publisher.Confirm(c.Request.Context(), c.GetInt("user_id"), uploadID)
		switch {
		case errors.Is(err, services.ErrUploadNeedsVerification):
			avatarUploadError(c, http.StatusForbidden, "email_verification_required", err.Error())
		case errors.Is(err, services.ErrAvatarUploadMissing):
			avatarUploadError(c, http.StatusNotFound, "avatar_upload_not_found", "Upload not found")
		case errors.Is(err, services.ErrInvalidAvatarObject):
			avatarUploadError(c, http.StatusBadRequest, "invalid_avatar_upload", err.Error())
		case err != nil:
			avatarUploadError(c, http.StatusServiceUnavailable, "avatar_upload_unavailable", "Could not publish the avatar")
		default:
			utils.SuccJSON(c, "Avatar uploaded successfully", gin.H{"avatar_url": url})
		}
	})
	protected.DELETE("/me/avatar", func(c *gin.Context) {
		if publisher == nil || publisher.Delete(c.Request.Context(), c.GetInt("user_id")) != nil {
			avatarUploadError(c, http.StatusServiceUnavailable, "avatar_upload_unavailable", "Could not remove the avatar")
			return
		}
		c.Status(http.StatusNoContent)
	})
}

func avatarUploadError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
