package middleware

import (
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ConfigureTrustedProxies permits forwarded client IPs only from explicit proxy addresses.
func ConfigureTrustedProxies(router *gin.Engine, value string) error {
	var addresses []string
	if strings.TrimSpace(value) != "" {
		for _, entry := range strings.Split(value, ",") {
			address, err := netip.ParseAddr(strings.TrimSpace(entry))
			if err != nil || address.Zone() != "" || address.IsUnspecified() {
				return fmt.Errorf("TRUSTED_PROXY_IPS must contain only comma-separated proxy IP addresses")
			}
			addresses = append(addresses, address.Unmap().String())
		}
	}
	router.ForwardedByClientIP = true
	router.RemoteIPHeaders = []string{"X-Forwarded-For"}
	return router.SetTrustedProxies(addresses)
}

func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		requestID := uuid.NewString()
		c.Header("X-Request-ID", requestID)

		c.Next()

		logger.Info("http_request",
			"request_id", requestID,
			"client_ip", c.ClientIP(),
			"method", c.Request.Method,
			"route", c.FullPath(),
			"status", c.Writer.Status(),
			"duration_ms", time.Since(started).Milliseconds(),
		)
	}
}
