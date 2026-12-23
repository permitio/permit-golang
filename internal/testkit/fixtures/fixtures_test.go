package fixtures

import (
	"math"
	"testing"
)

// TestNegativeZero checks the sign bit, as -0.0 equals 0.
func TestNegativeZero(t *testing.T) {
	if got := NegativeZero(); got != 0 || !math.Signbit(got) {
		t.Errorf("NegativeZero() = %g, want -0", got)
	}
}
