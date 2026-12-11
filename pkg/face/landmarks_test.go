package face

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFaceTurn(t *testing.T) {
	require.Zero(t, *faceTurn(0, 0, 10, 0, 5, 6))
	require.Equal(t, float32(-0.3), *faceTurn(0, 0, 10, 0, 2, 6))
	require.Equal(t, float32(0.3), *faceTurn(0, 0, 10, 0, 8, 6))
	// Rotating all three landmarks by 90 degrees preserves the signed estimate.
	require.Equal(t, float32(0.3), *faceTurn(0, 0, 0, 10, -6, 8))
	require.Nil(t, faceTurn(1, 1, 1, 1, 4, 3))
}
