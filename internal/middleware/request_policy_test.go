package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRequestBodyLimit(t *testing.T) {
	router := gin.New()
	router.Use(RequestBodyLimit())
	router.POST("/auth/signin", func(c *gin.Context) {
		n, err := io.Copy(io.Discard, c.Request.Body)
		require.NoError(t, err)
		require.EqualValues(t, maxRequestBodyBytes, n)
		c.Status(http.StatusNoContent)
	})
	for _, tt := range []struct {
		name    string
		size    int
		chunked bool
		status  int
	}{
		{"at limit", maxRequestBodyBytes, false, 204},
		{"above limit", maxRequestBodyBytes + 1, false, 413},
		{"chunked above limit", maxRequestBodyBytes + 1, true, 413},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/auth/signin", strings.NewReader(strings.Repeat("x", tt.size)))
			if tt.chunked {
				request.ContentLength = -1
				request.TransferEncoding = []string{"chunked"}
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tt.status, response.Code)
			if tt.status == http.StatusRequestEntityTooLarge {
				require.Contains(t, response.Body.String(), "body_too_large")
			}
		})
	}
}

func TestAuthRateLimitMiddleware(t *testing.T) {
	router := gin.New()
	require.NoError(t, ConfigureTrustedProxies(router, ""))
	router.Use(CORSMiddleware("https://app.example.test"), AuthRateLimitMiddleware())
	handler := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	router.POST("/auth/signin", handler)
	router.POST("/auth/verify-email-otp", handler)
	router.POST("/rides/nearby", handler)
	request := func(method, path, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		req.Header.Set("Origin", "https://app.example.test")
		req.Header.Set("X-Forwarded-For", "192.0.2.99")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	for i := 0; i < 20; i++ {
		require.Equal(t, http.StatusNoContent, request(http.MethodPost, "/auth/signin", "192.0.2.1:1234").Code)
	}
	limited := request(http.MethodPost, "/auth/verify-email-otp", "192.0.2.1:1234")
	require.Equal(t, http.StatusTooManyRequests, limited.Code)
	require.Equal(t, "1", limited.Header().Get("Retry-After"))
	require.Equal(t, "https://app.example.test", limited.Header().Get("Access-Control-Allow-Origin"))
	require.Contains(t, limited.Body.String(), "rate_limited")
	require.Equal(t, http.StatusNoContent, request(http.MethodOptions, "/auth/signin", "192.0.2.1:1234").Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodPost, "/auth/signin", "192.0.2.2:1234").Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodPost, "/rides/nearby", "192.0.2.1:1234").Code)
}

func TestAuthRateLimitUsesClientIPBehindTrustedCIDR(t *testing.T) {
	router := gin.New()
	require.NoError(t, ConfigureTrustedProxies(router, "172.30.1.9/24"))
	router.Use(AuthRateLimitMiddleware())
	router.POST("/auth/signin", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	send := func(client string) int {
		req := httptest.NewRequest(http.MethodPost, "/auth/signin", nil)
		req.RemoteAddr = "172.30.1.8:1234"
		req.Header.Set("X-Forwarded-For", client)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response.Code
	}
	for range 20 {
		require.Equal(t, http.StatusNoContent, send("192.0.2.11"))
	}
	require.Equal(t, http.StatusTooManyRequests, send("192.0.2.11"))
	require.Equal(t, http.StatusNoContent, send("192.0.2.12"))
}
