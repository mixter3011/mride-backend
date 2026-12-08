package middleware

import (
	"net/http"
	"time"

	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
)

// RequireRecentEmailVerification applies the configured age limit and always
// requires verification for ride creation, joining, and avatar publication.
func RequireRecentEmailVerification(auth *services.AuthSvc, period time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.FullPath() {
		case "/me", "/auth/profile", "/auth/send-email-otp", "/auth/verify-email-otp", "/auth/logout", "/auth/logout-all":
			c.Next()
			return
		case "/ride/create", "/ride/:id/join", "/me/avatar/upload-url", "/me/avatar/confirm":
			// These actions require verification even without an age limit.
		default:
			if period == 0 {
				c.Next()
				return
			}
		}
		var cutoff time.Time
		if period > 0 {
			cutoff = time.Now().UTC().Add(-period)
		}
		verified, err := auth.HasRecentEmailVerification(c.Request.Context(), c.GetInt("user_id"), cutoff)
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
