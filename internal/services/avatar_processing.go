package services

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

func prepareAvatar(body []byte, contentType string) ([]byte, error) {
	if http.DetectContentType(body) != contentType {
		return nil, ErrInvalidAvatarObject
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
		return nil, ErrInvalidAvatarObject
	}
	source, _, err := image.Decode(bytes.NewReader(body))
	if err != nil || source.Bounds().Dx() != cfg.Width || source.Bounds().Dy() != cfg.Height {
		return nil, ErrInvalidAvatarObject
	}
	bounds := source.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	centerX := bounds.Min.X + (bounds.Dx()-side)/2
	centerY := bounds.Min.Y + (bounds.Dy()-side)/2
	crop := image.Rect(centerX, centerY, centerX+side, centerY+side)
	result := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	draw.ApproxBiLinear.Scale(result, result.Bounds(), source, crop, draw.Src, nil)
	var output bytes.Buffer
	if err := nativewebp.Encode(&output, result, nil); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
