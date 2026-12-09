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

func TestSensitiveRoutePolicies(t *testing.T) {
	router := gin.New()
	require.NoError(t, ConfigureTrustedProxies(router, ""))
	router.Use(SecurityHeaders(), CORSMiddleware("https://app.example.test"), RateLimitMiddleware(), AuthRateLimitMiddleware(), RequestBodyLimit())
	seen := 0
	terminal := func(c *gin.Context) {
		seen++
		c.Status(http.StatusNoContent)
	}
	authPaths := []string{"/auth/signin", "/auth/refresh", "/auth/send-email-otp", "/auth/verify-otp", "/update/phone/request-update", "/update/phone/confirm-update"}
	for _, path := range authPaths {
		router.POST(path, terminal)
	}
	docs := router.Group("/driver/documents", func(c *gin.Context) {
		// Stand in for access-token authentication. Each fixture account has its own budget.
		if c.GetHeader("Authorization") == "Bearer fixture-account-two" {
			c.Set("user_id", 2)
		} else {
			c.Set("user_id", 1)
		}
	}, DriverDocumentRateLimitMiddleware())
	docs.POST("/upload-url", terminal)
	docs.POST("/submit", terminal)
	docPaths := []string{"/driver/documents/upload-url", "/driver/documents/submit"}

	request := func(method, path, address, token string, oversized bool) *httptest.ResponseRecorder {
		t.Helper()
		var body io.Reader
		if oversized {
			body = strings.NewReader(strings.Repeat("x", maxRequestBodyBytes+1))
		}
		req := httptest.NewRequest(method, path, body)
		req.RemoteAddr = address
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "https://app.example.test")
		if oversized {
			req.ContentLength = -1
			req.TransferEncoding = []string{"chunked"}
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
		require.Equal(t, "DENY", out.Header().Get("X-Frame-Options"))
		require.NotEmpty(t, out.Header().Get("Strict-Transport-Security"))
		require.Equal(t, "https://app.example.test", out.Header().Get("Access-Control-Allow-Origin"))
		if method != http.MethodOptions {
			require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		}
		return out
	}
	for _, path := range append(authPaths, docPaths...) {
		out := request(http.MethodPost, path, "192.0.2.81:1234", "fixture-account-one", true)
		require.Equal(t, http.StatusRequestEntityTooLarge, out.Code)
		require.Contains(t, out.Body.String(), `"body_too_large"`)
	}
	require.Zero(t, seen)

	for i := range 20 {
		out := request(http.MethodPost, authPaths[i%len(authPaths)], "192.0.2.82:1234", "fixture-account-one", false)
		require.Equal(t, http.StatusNoContent, out.Code)
	}
	for _, path := range authPaths {
		out := request(http.MethodPost, path, "192.0.2.82:1234", "fixture-account-one", false)
		require.Equal(t, http.StatusTooManyRequests, out.Code)
		require.Equal(t, "1", out.Header().Get("Retry-After"))
		require.Contains(t, out.Body.String(), `"rate_limited"`)
	}

	for range 10 {
		out := request(http.MethodPost, docPaths[0], "192.0.2.83:1234", "fixture-account-one", false)
		require.Equal(t, http.StatusNoContent, out.Code)
	}
	for _, path := range docPaths {
		out := request(http.MethodPost, path, "192.0.2.84:1234", "fixture-account-one", false)
		require.Equal(t, http.StatusTooManyRequests, out.Code)
		require.Equal(t, "1", out.Header().Get("Retry-After"))
		require.Contains(t, out.Body.String(), `"rate_limited"`)
	}
	require.Equal(t, http.StatusNoContent, request(http.MethodPost, docPaths[1], "192.0.2.83:1234", "fixture-account-two", false).Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodOptions, docPaths[1], "192.0.2.83:1234", "fixture-account-one", false).Code)
	require.Equal(t, 31, seen)
}
