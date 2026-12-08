package verification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestOCRSidecarFixtures(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("Tesseract is required to run the OCR fixtures")
	}
	server := httptest.NewServer(NewOCRSidecar())
	defer server.Close()
	provider, err := NewOCRProvider(server.URL + "/extract")
	require.NoError(t, err)

	fixtures := []struct {
		kind      DocumentKind
		mediaType string
		lines     []string
		want      Evidence
	}{
		{DrivingLicence, "image/png", []string{"NAME: SAMPLE DRIVER", "DL NO: DL 24680", "VALID TILL: 30/06/2031"},
			Evidence{Name: "SAMPLE DRIVER", Number: "DL 24680", ExpiryDate: "2031-06-30"}},
		{Registration, "image/jpeg", []string{"OWNER NAME: SAMPLE OWNER", "RC NO: RC 35790", "REGISTRATION NO: HR 51 AB 2468", "EXPIRY DATE: 31/12/2032"},
			Evidence{Name: "SAMPLE OWNER", Number: "RC 35790", ExpiryDate: "2032-12-31", Plate: "HR51AB2468"}},
		{Insurance, "application/pdf", []string{"INSURED NAME: SAMPLE OWNER", "POLICY NO: POLICY 35790", "VEHICLE NO: HR 51 AB 2468", "VALID UNTIL: 31/12/2032"},
			Evidence{Name: "SAMPLE OWNER", Number: "POLICY 35790", ExpiryDate: "2032-12-31", Plate: "HR51AB2468"}},
	}
	for _, fixture := range fixtures {
		t.Run(string(fixture.kind), func(t *testing.T) {
			var body []byte
			if fixture.mediaType == "application/pdf" {
				if _, err := exec.LookPath("pdftoppm"); err != nil {
					t.Skip("Poppler pdftoppm is required to run the PDF fixture")
				}
				body = sampleOCRPDF(fixture.lines)
			} else {
				body = sampleOCRImage(t, fixture.mediaType, fixture.lines)
			}
			got, err := provider.Extract(context.Background(), Document{Kind: fixture.kind,
				MediaType: fixture.mediaType, Content: bytes.NewReader(body)})
			require.NoError(t, err)
			require.Equal(t, fixture.want, got)
		})
	}

	blank := sampleOCRImage(t, "image/png", nil)
	got, err := provider.Extract(context.Background(), Document{Kind: DrivingLicence,
		MediaType: "image/png", Content: bytes.NewReader(blank)})
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestOCRSidecarBoundsAndFailures(t *testing.T) {
	body := sampleOCRImage(t, "image/png", nil)
	in := make(chan struct{})
	sidecar := newOCRSidecar(func(ctx context.Context, _ string, _ []byte) (string, error) {
		close(in)
		<-ctx.Done()
		return "SENSITIVE-OUTPUT", ctx.Err()
	}, time.Second)
	server := httptest.NewServer(sidecar)
	defer server.Close()
	provider, err := NewOCRProvider(server.URL + "/extract")
	require.NoError(t, err)

	first := make(chan error, 1)
	caller, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, err := provider.Extract(caller, Document{Kind: DrivingLicence,
			MediaType: "image/png", Content: bytes.NewReader(body)})
		first <- err
	}()
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		t.Fatal("OCR worker did not start")
	}
	busy := httptest.NewRequest(http.MethodPost, "/extract", bytes.NewReader(body))
	busy.Header.Set("Content-Type", "image/png")
	busy.Header.Set(ocrKindHeader, string(DrivingLicence))
	busyResponse := httptest.NewRecorder()
	sidecar.ServeHTTP(busyResponse, busy)
	require.Equal(t, http.StatusServiceUnavailable, busyResponse.Code)
	cancel()
	require.ErrorIs(t, <-first, ErrProviderUnavailable)

	for _, tc := range []struct {
		name  string
		bytes []byte
		media string
		code  int
	}{
		{"unreadable", []byte("invalid image"), "image/png", http.StatusUnprocessableEntity},
		{"unsupported", body, "image/gif", http.StatusUnsupportedMediaType},
		{"oversized", make([]byte, maxOCRDocumentBytes+1), "image/png", http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/extract", bytes.NewReader(tc.bytes))
			request.Header.Set("Content-Type", tc.media)
			request.Header.Set(ocrKindHeader, string(DrivingLicence))
			response := httptest.NewRecorder()
			sidecar.ServeHTTP(response, request)
			require.Equal(t, tc.code, response.Code)
			require.Empty(t, response.Body.String())
		})
	}

	failedEngine := newOCRSidecar(func(context.Context, string, []byte) (string, error) {
		return "NAME: PRIVATE OWNER", errors.New("processor failure with sensitive text")
	}, time.Second)
	req := httptest.NewRequest(http.MethodPost, "/extract", bytes.NewReader(body))
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set(ocrKindHeader, string(DrivingLicence))
	res := httptest.NewRecorder()
	failedEngine.ServeHTTP(res, req)
	require.Equal(t, http.StatusServiceUnavailable, res.Code)
	require.Empty(t, res.Body.String())
}

func TestOCRProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"unreadable", http.StatusUnprocessableEntity, "", nil},
		{"unavailable", http.StatusServiceUnavailable, "secret in upstream response", ErrProviderUnavailable},
		{"invalid response", http.StatusOK, "secret in malformed JSON", ErrProviderUnavailable},
		{"large response", http.StatusOK, strings.Repeat("x", maxOCRResponseBytes+1), ErrProviderUnavailable},
		{"redirect", http.StatusTemporaryRedirect, "", ErrProviderUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/extract" {
					t.Error("provider followed a redirect")
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/redirected")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			provider, err := NewOCRProvider(server.URL + "/extract")
			require.NoError(t, err)
			got, err := provider.Extract(context.Background(), Document{Kind: DrivingLicence,
				MediaType: "image/png", Content: strings.NewReader("fixture")})
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, got)
		})
	}
	t.Run("transport timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		}))
		defer server.Close()
		provider, err := NewOCRProvider(server.URL + "/extract")
		require.NoError(t, err)
		provider.client.Timeout = 30 * time.Millisecond
		_, err = provider.Extract(context.Background(), Document{Kind: DrivingLicence,
			MediaType: "image/png", Content: strings.NewReader("fixture")})
		require.ErrorIs(t, err, ErrProviderUnavailable)
	})
}

func TestOCRCommandStopsAtDeadline(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep executable is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := runOCRCommand(ctx, nil, 1024, "sleep", "10")
	require.Error(t, err)
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	require.Less(t, time.Since(started), 2*time.Second)

	out := &boundedOCROutput{limit: 4}
	_, err = out.Write([]byte("1234"))
	require.NoError(t, err)
	_, err = out.Write([]byte("5"))
	require.ErrorIs(t, err, errOCRToolOutput)
	require.Equal(t, "1234", out.buffer.String())
}

func TestOCRFieldsRequireLabeledUnambiguousEvidence(t *testing.T) {
	got := parseOCRFields(Registration, "OWNER NAME: SAMPLE OWNER\nRC NO: CERT 123\nRC NO: CERT 456\n"+
		"DATE OF BIRTH: 21/03/1990\nEXPIRY DATE: 30/02/2032\nREGISTRATION NO: HR 51 AB 2468")
	require.Equal(t, ocrResult{Name: "SAMPLE OWNER", ExpiryDate: "", Plate: "HR51AB2468"}, got)
}

func sampleOCRImage(t *testing.T, media string, lines []string) []byte {
	t.Helper()
	parsed, err := opentype.Parse(goregular.TTF)
	require.NoError(t, err)
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 48, DPI: 72, Hinting: font.HintingFull})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, face.Close()) })
	img := image.NewGray(image.Rect(0, 0, 1100, 340))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	drawer := font.Drawer{Dst: img, Src: image.NewUniform(color.Black), Face: face}
	for i, line := range lines {
		drawer.Dot = fixed.P(36, 70+i*65)
		drawer.DrawString(line)
	}
	var encoded bytes.Buffer
	if media == "image/jpeg" {
		require.NoError(t, jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 95}))
	} else {
		require.NoError(t, png.Encode(&encoded, img))
	}
	return encoded.Bytes()
}

func sampleOCRPDF(lines []string) []byte {
	var page strings.Builder
	page.WriteString("BT /F1 27 Tf 42 420 Td 36 TL\n")
	for _, line := range lines {
		fmt.Fprintf(&page, "(%s) Tj T*\n", line)
	}
	page.WriteString("ET\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 480] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()),
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return pdf.Bytes()
}
