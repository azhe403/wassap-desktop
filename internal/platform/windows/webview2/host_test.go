//go:build windows

package webview2

import "testing"

// TestChildRect pins the embedded-session rectangle: right of the sidebar,
// clamped to zero for windows narrower than it.
func TestChildRect(t *testing.T) {
	cases := []struct {
		name       string
		pw, ph, sw int
		x, y, w, h int
	}{
		{"typical", 1000, 700, 68, 68, 0, 932, 700},
		{"exact sidebar", 68, 400, 68, 68, 0, 0, 400},
		{"narrower than sidebar", 50, 20, 68, 68, 0, 0, 20},
		{"no sidebar", 800, 600, 0, 0, 0, 800, 600},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, y, w, h := childRect(c.pw, c.ph, c.sw)
			if x != c.x || y != c.y || w != c.w || h != c.h {
				t.Fatalf("childRect(%d,%d,%d) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					c.pw, c.ph, c.sw, x, y, w, h, c.x, c.y, c.w, c.h)
			}
		})
	}
}
