package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccessLogClientIP(t *testing.T) {
	for _, tt := range []struct {
		name, proxies, remote, forwarded, wantIP string
	}{
		{"direct", "", "192.0.2.10:1000", "203.0.113.90", "192.0.2.10"},
		{"trusted proxy", " 192.0.2.10 ", "192.0.2.10:1000", "203.0.113.90", "203.0.113.90"},
		{"untrusted peer", "192.0.2.10", "192.0.2.11:1000", "203.0.113.90", "192.0.2.11"},
		{"no forwarded chain", "192.0.2.10", "192.0.2.10:1000", "", "192.0.2.10"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			router := gin.New()
			require.NoError(t, ConfigureTrustedProxies(router, tt.proxies))
			router.Use(AccessLog(slog.New(slog.NewJSONHandler(&logs, nil))))
			router.GET("/ws", func(c *gin.Context) { c.Status(http.StatusNoContent) })
			request := httptest.NewRequest(http.MethodGet, "/ws?token=private-test-value", nil)
			request.RemoteAddr = tt.remote
			request.Header.Set("X-Forwarded-For", tt.forwarded)
			request.Header.Set("X-Real-IP", "203.0.113.99")
			request.Header.Set("X-Request-ID", "untrusted-request-id")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			var log map[string]any
			require.NoError(t, json.Unmarshal(logs.Bytes(), &log))
			require.Equal(t, tt.wantIP, log["client_ip"])
			require.Equal(t, "/ws", log["route"])
			require.NotEmpty(t, response.Header().Get("X-Request-ID"))
			require.NotContains(t, logs.String(), "private-test-value")
			require.NotContains(t, logs.String(), "untrusted-request-id")
			require.Equal(t, response.Header().Get("X-Request-ID"), log["request_id"])
		})
	}
	require.Error(t, ConfigureTrustedProxies(gin.New(), "0.0.0.0/0"))
}
