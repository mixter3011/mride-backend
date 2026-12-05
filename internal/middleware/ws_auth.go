package middleware

import (
	"strings"

	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
)

func WebSocketAuthMiddleware(jwtSvc *services.JWTSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.Query("token")
		if token == "" {
			for _, part := range strings.Split(c.GetHeader("Sec-WebSocket-Protocol"), ",") {
				if value, ok := strings.CutPrefix(strings.TrimSpace(part), "access_token."); ok && value != "" {
					token = value
					break
				}
			}
		}
		if token == "" {
			if value, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); ok {
				token = strings.TrimSpace(value)
			}
		}

		if token == "" {
			WriteAuthFailure(c, services.ErrTokenInvalid, "Authentication required")
			return
		}

		claims, err := jwtSvc.ValidateAccess(c.Request.Context(), token)
		if err != nil {
			WriteAuthFailure(c, err, "Invalid token")
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("email", claims.Email)
		c.Set("access_token_expires_at", claims.ExpiresAt.Time)
		c.Next()
	}
}
