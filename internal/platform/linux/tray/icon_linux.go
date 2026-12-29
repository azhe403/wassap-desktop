package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// iconSize is enough for a high-density panel; the source icon would put a
// megabyte of pixels on the bus.
const iconSize = 64

// scaleIcon shrinks a PNG to fit the tray, averaging the covered pixels. It
// returns the input when that is already small or cannot be decoded.
func scaleIcon(data []byte) []byte {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	b := src.Bounds()
	if b.Dx() <= iconSize || b.Dy() <= iconSize {
		return data
	}
	dst := image.NewRGBA64(image.Rect(0, 0, iconSize, iconSize))
	for y := range iconSize {
		for x := range iconSize {
			var r, g, bl, a, n uint64
			for sy := b.Min.Y + y*b.Dy()/iconSize; sy < b.Min.Y+(y+1)*b.Dy()/iconSize; sy++ {
				for sx := b.Min.X + x*b.Dx()/iconSize; sx < b.Min.X+(x+1)*b.Dx()/iconSize; sx++ {
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			dst.SetRGBA64(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return data
	}
	return out.Bytes()
}
