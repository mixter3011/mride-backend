package middleware

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type RateLimiter struct {
	visitors map[string]*visitor
	mu       sync.RWMutex
	capacity int
	refill   int
}

type visitor struct {
	limiter  *TokenBucket
	lastSeen time.Time
}

type TokenBucket struct {
	tokens     int
	maxTokens  int
	refillRate int
	lastRefill time.Time
	mu         sync.Mutex
}

func NewTokenBucket(maxTokens, refillRate int) *TokenBucket {
	return &TokenBucket{
		tokens:     maxTokens,
		maxTokens:  maxTokens,
		refillRate: refillRate,
		lastRefill: time.Now(),
	}
}

func (tb *TokenBucket) Allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()

	tokensToAdd := int(elapsed * float64(tb.refillRate))
	if tokensToAdd > 0 {
		tb.tokens = min(tb.maxTokens, tb.tokens+tokensToAdd)
		tb.lastRefill = now
	}

	if tb.tokens > 0 {
		tb.tokens--
		return true
	}

	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func NewRateLimiter() *RateLimiter {
	return newRateLimiter(100, 10)
}

func newRateLimiter(capacity, refill int) *RateLimiter {
	rl := &RateLimiter{
		visitors: make(map[string]*visitor),
		capacity: capacity,
		refill:   refill,
	}

	go rl.cleanup()
	return rl
}

func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		rl.mu.Lock()
		for ip, v := range rl.visitors {
			if time.Since(v.lastSeen) > time.Hour {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

func (rl *RateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	v, exists := rl.visitors[ip]
	if !exists {
		v = &visitor{
			limiter: NewTokenBucket(rl.capacity, rl.refill),
		}
		rl.visitors[ip] = v
	}

	v.lastSeen = time.Now()
	return v.limiter.Allow()
}

var rateLimiter = NewRateLimiter()

func AuthRateLimitMiddleware() gin.HandlerFunc {
	limiter := newRateLimiter(20, 1)
	return func(c *gin.Context) {
		if isAuthPolicyPath(c.FullPath()) && !limiter.Allow(c.ClientIP()) {
			rejectRateLimit(c, "Too many authentication requests")
			return
		}
		c.Next()
	}
}

func isAuthPolicyPath(path string) bool {
	return strings.HasPrefix(path, "/auth/") || strings.HasPrefix(path, "/update/phone/")
}

// DriverDocumentRateLimitMiddleware shares a per-account budget across upload
// authorization and submission. Mount it after access-token authentication.
func DriverDocumentRateLimitMiddleware() gin.HandlerFunc {
	limiter := newRateLimiter(10, 1)
	return func(c *gin.Context) {
		if userID := c.GetInt("user_id"); userID > 0 && !limiter.Allow(strconv.Itoa(userID)) {
			rejectRateLimit(c, "Too many driver document requests")
			return
		}
		c.Next()
	}
}

func rejectRateLimit(c *gin.Context, message string) {
	c.Header("Retry-After", "1")
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error": gin.H{"code": "rate_limited", "message": message},
	})
}

func RateLimitMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()

		if !rateLimiter.Allow(ip) {
			c.Header("Retry-After", "1")
			utils.ErrJSON(c, http.StatusTooManyRequests, "Rate limit exceeded")
			c.Abort()
			return
		}

		c.Next()
	}
}
