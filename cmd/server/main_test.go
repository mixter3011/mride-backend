package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProductionStartupRequiresFirebase(t *testing.T) {
	if os.Getenv("MRIDE_TEST_PRODUCTION_STARTUP") == "1" {
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProductionStartupRequiresFirebase$")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"ENV=production", "JWT_SECRET=fixture-only-signing-key", "MRIDE_TEST_PRODUCTION_STARTUP=1"}
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(output), "Firebase credentials are required in production")
}
