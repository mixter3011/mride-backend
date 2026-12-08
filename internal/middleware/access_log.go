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

// ConfigureTrustedProxies permits forwarded client IPs from configured proxy addresses and subnets.
func ConfigureTrustedProxies(router *gin.Engine, value string) error {
	var addresses []string
	if strings.TrimSpace(value) != "" {
		for _, entry := range strings.Split(value, ",") {
			entry = strings.TrimSpace(entry)
			if prefix, err := netip.ParsePrefix(entry); err == nil {
				if prefix.Bits() == 0 || prefix.Addr().Is4In6() {
					return fmt.Errorf("TRUSTED_PROXY_IPS requires a specific IPv4 or IPv6 subnet")
				}
				addresses = append(addresses, prefix.Masked().String())
				continue
			}
			address, err := netip.ParseAddr(entry)
			if err != nil || address.Zone() != "" || address.IsUnspecified() {
				return fmt.Errorf("TRUSTED_PROXY_IPS must contain comma-separated IP addresses or CIDR subnets")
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
