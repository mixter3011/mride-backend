package middleware

import (
	"net/http"
	"time"

	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
)

func RequireRecentEmailVerification(auth *services.AuthSvc, period time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if period == 0 {
			c.Next()
			return
		}
		switch c.FullPath() {
		case "/me", "/auth/profile", "/auth/send-email-otp", "/auth/verify-email-otp", "/auth/logout", "/auth/logout-all":
			c.Next()
			return
		}
		verified, err := auth.HasRecentEmailVerification(c.Request.Context(), c.GetInt("user_id"), time.Now().UTC().Add(-period))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{
				"code": "verification_unavailable", "message": "Email verification temporarily unavailable",
			}})
			return
		}
		if !verified {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": gin.H{
				"code": "email_verification_required", "message": "Verify your institute email address to continue",
			}})
			return
		}
		c.Next()
	}
}
