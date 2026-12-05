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
