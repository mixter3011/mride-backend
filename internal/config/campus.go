package config

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"mride-backend/internal/models"
)

func (c *Config) CampusPoint() (*models.PlacePoint, error) {
	address := strings.TrimSpace(c.CampusAddress)
	latValue := strings.TrimSpace(c.CampusLatitude)
	lngValue := strings.TrimSpace(c.CampusLongitude)
	if address == "" && latValue == "" && lngValue == "" {
		return nil, nil
	}
	lat, latErr := strconv.ParseFloat(latValue, 64)
	lng, lngErr := strconv.ParseFloat(lngValue, 64)
	if address == "" || utf8.RuneCountInString(address) > 255 || latErr != nil || lngErr != nil ||
		!(lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180) {
		return nil, errors.New("campus requires CAMPUS_ADDRESS and valid CAMPUS_LATITUDE and CAMPUS_LONGITUDE")
	}
	return &models.PlacePoint{Address: address, Latitude: lat, Longitude: lng}, nil
}
