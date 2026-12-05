package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestHealthProbes(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		pingError  error
		wantPings  int
		wantStatus int
		wantBody   string
	}{
		{"live", "GET", "/healthz", errors.New("database down"), 0, 200, `{"status":"ok"}`},
		{"live HEAD", "HEAD", "/healthz", errors.New("database down"), 0, 200, ""},
		{"ready", "GET", "/readyz", nil, 1, 200, `{"status":"ready"}`},
		{"ready HEAD", "HEAD", "/readyz", nil, 1, 200, ""},
		{"unavailable", "GET", "/readyz", errors.New("private database detail"), 1, 503,
			`{"error":{"code":"database_unavailable","message":"Database is unavailable"}}`},
		{"unavailable HEAD", "HEAD", "/readyz", errors.New("database down"), 1, 503, ""},
		{"canceled", "GET", "/readyz", context.Canceled, 1, 503,
			`{"error":{"code":"database_unavailable","message":"Database is unavailable"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			pings := 0
			RegisterHealthProbes(router, func(ctx context.Context) error {
				pings++
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 2*time.Second)
				if tt.pingError == context.Canceled {
					return ctx.Err()
				}
				return tt.pingError
			})

			request := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.pingError == context.Canceled {
				ctx, cancel := context.WithCancel(request.Context())
				cancel()
				request = request.WithContext(ctx)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			require.Equal(t, tt.wantStatus, response.Code)
			require.Equal(t, tt.wantPings, pings)
			if tt.method == http.MethodHead {
				require.Empty(t, response.Body.String())
			} else {
				require.JSONEq(t, tt.wantBody, response.Body.String())
			}
		})
	}
}
