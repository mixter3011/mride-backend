package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"time"
)

const (
	maxOCRPixels      = 16_000_000
	pdfRenderSize     = 2400
	maxOCRTextBytes   = 64 * 1024
	ocrProcessTimeout = 15 * time.Second
)

var (
	errUnreadableOCR = errors.New("document is unreadable")
	errOCRToolOutput = errors.New("OCR tool output exceeds the limit")
)

type ocrEngine func(context.Context, string, []byte) (string, error)

// NewOCRSidecar serves the OCR protocol for callers on the private network.
func NewOCRSidecar() http.Handler {
	return newOCRSidecar(extractOCRText, ocrProcessTimeout)
}

func newOCRSidecar(extract ocrEngine, timeout time.Duration) http.Handler {
	mux := http.NewServeMux()
	slot := make(chan struct{}, 1)
	mux.HandleFunc("POST /extract", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		kind, mediaType := DocumentKind(r.Header.Get(ocrKindHeader)), r.Header.Get("Content-Type")
		if !supportedOCRDocument(kind, mediaType) {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxOCRDocumentBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
			} else {
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		if http.DetectContentType(body) != mediaType {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		if mediaType != "application/pdf" {
			config, _, err := image.DecodeConfig(bytes.NewReader(body))
			if err != nil || config.Width < 1 || config.Height < 1 || config.Width > maxOCRPixels/config.Height {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
		}
		text, err := extract(ctx, mediaType, body)
		switch {
		case ctx.Err() != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		case errors.Is(err, errUnreadableOCR):
			w.WriteHeader(http.StatusUnprocessableEntity)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(parseOCRFields(kind, text))
		}
	})
	return mux
}

func extractOCRText(ctx context.Context, mediaType string, body []byte) (string, error) {
	if mediaType == "application/pdf" {
		// Render the first page as bounded grayscale PGM into memory.
		page, err := runOCRCommand(ctx, body, pdfRenderSize*pdfRenderSize+4096,
			"pdftoppm", "-f", "1", "-l", "1", "-singlefile", "-scale-to", strconv.Itoa(pdfRenderSize), "-gray", "-")
		if err != nil {
			var exit *exec.ExitError
			if ctx.Err() == nil && errors.As(err, &exit) && (exit.ExitCode() == 1 || exit.ExitCode() == 3) {
				return "", errUnreadableOCR
			}
			return "", err
		}
		body = page
	}
	text, err := runOCRCommand(ctx, body, maxOCRTextBytes, "tesseract", "stdin", "stdout", "-l", "eng", "--psm", "6")
	if err != nil {
		return "", err
	}
	return string(text), nil
}

func runOCRCommand(ctx context.Context, body []byte, limit int, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(body)
	cmd.WaitDelay = time.Second
	out := &boundedOCROutput{limit: limit}
	cmd.Stdout = out
	// The CLI may include text from the document in stderr.
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.buffer.Bytes(), nil
}

type boundedOCROutput struct {
	buffer bytes.Buffer
	limit  int
}

func (out *boundedOCROutput) Write(data []byte) (int, error) {
	if len(data) > out.limit-out.buffer.Len() {
		return 0, errOCRToolOutput
	}
	return out.buffer.Write(data)
}
