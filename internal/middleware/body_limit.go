package middleware

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

const maxRequestBodyBytes = 1 << 20

func RequestBodyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body == nil || c.Request.Body == http.NoBody {
			c.Next()
			return
		}
		reject := func() {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": gin.H{"code": "body_too_large", "message": "Request body exceeds 1 MiB"},
			})
		}
		if c.Request.ContentLength > maxRequestBodyBytes {
			reject()
			return
		}

		// Check chunked bodies before the handler reads or acts on them.
		body := http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
		defer body.Close()
		data, err := io.ReadAll(body)
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			reject()
		case err != nil:
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
				"error": gin.H{"code": "invalid_body", "message": "Could not read request body"},
			})
		default:
			c.Request.Body = io.NopCloser(bytes.NewReader(data))
			c.Next()
		}
	}
}
