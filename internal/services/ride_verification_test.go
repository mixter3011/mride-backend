package services

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMaskRidePlate(t *testing.T) {
	for _, tc := range []struct {
		plate string
		want  string
	}{
		{"hr-51 ab 0123", "****0123"},
		{"", ""},
		{"0123", ""},
		{"HR51AB12", ""},
		{"HR51@AB0123", ""},
		{"HR51АB0123", ""},
	} {
		t.Run(tc.plate, func(t *testing.T) {
			require.Equal(t, tc.want, maskRidePlate(tc.plate))
		})
	}
}
