package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateJWTSecret(t *testing.T) {
	for _, key := range []string{"", "  ", "default-secret", " default-secret "} {
		config := Config{JWTSecret: key}
		require.Error(t, config.ValidateJWTSecret())
	}
	config := Config{JWTSecret: "persistent-fixture-key"}
	require.NoError(t, config.ValidateJWTSecret())
}

func TestCampusPointConfiguration(t *testing.T) {
	point, err := (&Config{}).CampusPoint()
	require.NoError(t, err)
	require.Nil(t, point)
	cfg := &Config{CampusAddress: " Test campus ", CampusLatitude: "0", CampusLongitude: "77.3"}
	point, err = cfg.CampusPoint()
	require.NoError(t, err)
	require.Equal(t, "Test campus", point.Address)
	require.Equal(t, 0.0, point.Latitude)
	require.Equal(t, 77.3, point.Longitude)
	for _, invalid := range []string{"", "NaN", "Infinity", "91"} {
		cfg.CampusLatitude = invalid
		_, err := cfg.CampusPoint()
		require.Error(t, err)
	}
}
