package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirebaseCredentialsComeFromEnvironment(t *testing.T) {
	t.Setenv("FIREBASE_CREDENTIALS", "")
	t.Setenv("FIREBASE_CREDENTIALS_FILE", "")
	require.Empty(t, loadFirebaseCredentials())
	path := filepath.Join(t.TempDir(), "fixture.json")
	const file = `{"type":"service_account","project_id":"fixture-file"}`
	require.NoError(t, os.WriteFile(path, []byte(file), 0600))
	t.Setenv("FIREBASE_CREDENTIALS_FILE", path)
	require.Equal(t, file, loadFirebaseCredentials())
	const inline = `{"type":"service_account","project_id":"fixture-inline"}`
	t.Setenv("FIREBASE_CREDENTIALS", inline)
	require.Equal(t, inline, loadFirebaseCredentials())
}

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
