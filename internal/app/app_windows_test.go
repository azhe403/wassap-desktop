//go:build windows

package app

import "testing"

// TestTitleBarHeightPhysical pins the CSS-pixel to physical-pixel conversion
// of the custom title bar height across common Windows display scalings.
func TestTitleBarHeightPhysical(t *testing.T) {
	cases := []struct {
		dpi  uint32
		want int
	}{
		{0, 36},   // unknown DPI falls back to 96
		{96, 36},  // 100%
		{120, 45}, // 125%
		{144, 54}, // 150%
	}
	for _, c := range cases {
		if got := titleBarHeightPhysical(c.dpi); got != c.want {
			t.Errorf("titleBarHeightPhysical(%d) = %d, want %d", c.dpi, got, c.want)
		}
	}
}
