//go:build windows

package webview2

import "testing"

// TestChildRect pins the embedded-session rectangle: right of the sidebar,
// below the title bar, clamped to zero for windows smaller than the chrome.
func TestChildRect(t *testing.T) {
	cases := []struct {
		name           string
		pw, ph, sw, ct int
		x, y, w, h     int
	}{
		{"typical", 1000, 700, 68, 36, 68, 36, 932, 664},
		{"exact chrome", 68, 36, 68, 36, 68, 36, 0, 0},
		{"smaller than chrome", 50, 20, 68, 36, 68, 36, 0, 0},
		{"no chrome", 800, 600, 0, 0, 0, 0, 800, 600},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, y, w, h := childRect(c.pw, c.ph, c.sw, c.ct)
			if x != c.x || y != c.y || w != c.w || h != c.h {
				t.Fatalf("childRect(%d,%d,%d,%d) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					c.pw, c.ph, c.sw, c.ct, x, y, w, h, c.x, c.y, c.w, c.h)
			}
		})
	}
}
