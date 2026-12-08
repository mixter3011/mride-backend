package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	maxOCRDocumentBytes = 10 * 1024 * 1024
	maxOCRResponseBytes = 4096
	ocrKindHeader       = "X-Document-Kind"
)

type ocrResult struct {
	Name       string `json:"name,omitempty"`
	Number     string `json:"number,omitempty"`
	ExpiryDate string `json:"expiry_date,omitempty"`
	Plate      string `json:"plate,omitempty"`
}

// OCRProvider requests evidence from the private OCR sidecar.
type OCRProvider struct {
	endpoint string
	client   *http.Client
}

func NewOCRProvider(endpoint string) (*OCRProvider, error) {
	target, err := url.Parse(endpoint)
	if err != nil || target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") ||
		target.User != nil || target.ForceQuery || target.RawQuery != "" || target.Fragment != "" {
		return nil, errors.New("OCR endpoint must be an absolute HTTP or HTTPS URL without credentials, a query, or a fragment")
	}
	return &OCRProvider{
		endpoint: target.String(),
		client: &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
				TLSHandshakeTimeout: 3 * time.Second,
				MaxIdleConnsPerHost: 2,
				IdleConnTimeout:     30 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (p *OCRProvider) Extract(ctx context.Context, doc Document) (Evidence, error) {
	if ctx.Err() != nil || doc.Content == nil || !supportedOCRDocument(doc.Kind, doc.MediaType) {
		return Evidence{}, ErrProviderUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(doc.Content, maxOCRDocumentBytes+1))
	if err != nil || len(body) > maxOCRDocumentBytes {
		return Evidence{}, ErrProviderUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return Evidence{}, ErrProviderUnavailable
	}
	req.Header.Set("Content-Type", doc.MediaType)
	req.Header.Set(ocrKindHeader, string(doc.Kind))
	response, err := p.client.Do(req)
	if err != nil {
		return Evidence{}, ErrProviderUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnprocessableEntity {
		return Evidence{}, nil
	}
	if response.StatusCode != http.StatusOK {
		return Evidence{}, ErrProviderUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxOCRResponseBytes+1))
	if err != nil || len(data) > maxOCRResponseBytes {
		return Evidence{}, ErrProviderUnavailable
	}
	var result *ocrResult
	if err := json.Unmarshal(data, &result); err != nil || result == nil {
		return Evidence{}, ErrProviderUnavailable
	}
	return Evidence(*result), nil
}

func supportedOCRDocument(kind DocumentKind, mediaType string) bool {
	if kind != DrivingLicence && kind != Registration && kind != Insurance {
		return false
	}
	return mediaType == "image/jpeg" || mediaType == "image/png" || mediaType == "application/pdf"
}

var _ VerificationProvider = (*OCRProvider)(nil)
