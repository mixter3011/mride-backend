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

const nearbyLogFieldsKey = "nearby_log_fields"

func SetNearbyLogFields(c *gin.Context, fields []slog.Attr) {
	c.Set(nearbyLogFieldsKey, fields)
}

func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		requestID := uuid.NewString()
		c.Header("X-Request-ID", requestID)

		c.Next()

		fields := []slog.Attr{
			slog.String("request_id", requestID),
			slog.String("client_ip", c.ClientIP()),
			slog.String("method", c.Request.Method),
			slog.String("route", c.FullPath()),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("duration_ms", time.Since(started).Milliseconds()),
		}
		if c.Request.Method == "GET" && c.FullPath() == "/rides/nearby" {
			if userID := c.GetInt("user_id"); userID > 0 {
				fields = append(fields, slog.Int("user_id", userID))
			}
			nearby, _ := c.Get(nearbyLogFieldsKey)
			attrs, _ := nearby.([]slog.Attr)
			fields = append(fields, attrs...)
		}
		logger.LogAttrs(c.Request.Context(), slog.LevelInfo, "http_request", fields...)
	}
}
