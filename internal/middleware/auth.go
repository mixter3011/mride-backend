package middleware

import (
	"errors"
	"net/http"
	"strings"

	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
)

func AuthMiddleware(jwtSvc *services.JWTSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			WriteAuthFailure(c, services.ErrTokenInvalid, "Authorization header required")
			return
		}

		tokenParts := strings.Split(authHeader, " ")
		if len(tokenParts) != 2 || tokenParts[0] != "Bearer" {
			WriteAuthFailure(c, services.ErrTokenInvalid, "Invalid authorization format")
			return
		}

		claims, err := jwtSvc.ValidateAccess(c.Request.Context(), tokenParts[1])
		if err != nil {
			WriteAuthFailure(c, err, "Invalid token")
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("email", claims.Email)
		c.Set("session_id", claims.SessionID)
		c.Next()
	}
}

// WriteAuthFailure adds a code while preserving the string error on existing routes.
func WriteAuthFailure(c *gin.Context, err error, message string) {
	status, code := http.StatusUnauthorized, "token_invalid"
	switch {
	case errors.Is(err, services.ErrTokenExpired):
		code = "token_expired"
	case !errors.Is(err, services.ErrTokenInvalid):
		status, code, message = http.StatusServiceUnavailable, "auth_unavailable", "Authentication temporarily unavailable"
	}
	c.Header("X-Auth-Error-Code", code)
	switch c.FullPath() {
	case "/admin/driver-documents", "/admin/driver-documents/:id/approve", "/admin/driver-documents/:id/reject", "/admin/users/:id/avatar",
		"/me", "/me/notification-preferences", "/me/avatar", "/me/avatar/confirm", "/me/avatar/upload-url", "/auth/logout-all", "/places/campus", "/places/recent", "/places/saved", "/places/saved/:id", "/places/settings", "/driver/status", "/driver/documents/upload-url", "/driver/documents/submit", "/rides/:id/driver-verification":
		c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
	default:
		c.AbortWithStatusJSON(status, gin.H{"error": message, "code": code})
	}
}
