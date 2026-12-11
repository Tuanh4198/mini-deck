package main

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
)

const avatarPx = 96

// profileAvatar returns the profile's picture (as Chrome shows it) shrunk to a small PNG, base64.
// Empty when the profile has no picture; the phone then shows the letter badge.
func profileAvatar(dir string) string {
	f, err := os.Open(filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "User Data", dir, "Google Profile Picture.png"))
	if err != nil {
		return ""
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	if png.Encode(&buf, shrink(src, avatarPx)) != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// shrink scales to size×size by averaging each source block (enough for a small avatar).
func shrink(src image.Image, size int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/size, b.Min.Y+(y+1)*b.Dy()/size
		for x := 0; x < size; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/size, b.Min.X+(x+1)*b.Dx()/size
			var r, g, bl, a, n uint32
			for sy := y0; sy < max(y1, y0+1); sy++ {
				for sx := x0; sx < max(x1, x0+1); sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/n>>8), uint8(g/n>>8), uint8(bl/n>>8), uint8(a/n>>8)
		}
	}
	return dst
}
