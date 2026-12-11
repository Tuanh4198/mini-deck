package main

import (
	"bytes"
	"embed"
	"image"
	"image/draw"
	"image/png"
	"log"
	"math"
	"strings"
)

//go:embed fx/*.png
var fxFiles embed.FS

// sprite is a premultiplied RGBA image (Fluent Emoji 3D, MIT, see fx/LICENSE-fluentui-emoji.txt).
type sprite struct {
	w, h int
	pix  []byte
}

// sprites holds decoded images only while effects play; dropSprites frees them when idle.
var sprites = map[string]*sprite{}

// spr returns a decoded sprite, decoding it on first use; "name_m" is the mirror image of "name".
// The names are fixed in code, so a missing file is a build mistake: an empty sprite draws nothing.
func spr(name string) *sprite {
	if s, ok := sprites[name]; ok {
		return s
	}
	s, err := decodeSprite(name)
	if err != nil {
		log.Printf("sprite %s: %v", name, err)
		s = &sprite{}
	}
	sprites[name] = s
	return s
}

func decodeSprite(name string) (*sprite, error) {
	if base, ok := strings.CutSuffix(name, "_m"); ok {
		return spr(base).mirrored(), nil
	}
	data, err := fxFiles.ReadFile("fx/" + name + ".png")
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return &sprite{w: rgba.Rect.Dx(), h: rgba.Rect.Dy(), pix: rgba.Pix}, nil
}

func dropSprites() { sprites = map[string]*sprite{} }
func (s *sprite) mirrored() *sprite {
	m := &sprite{w: s.w, h: s.h, pix: make([]byte, len(s.pix))}
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			copy(m.pix[(y*s.w+x)*4:][:4], s.pix[(y*s.w+s.w-1-x)*4:][:4])
		}
	}
	return m
}

// canvas is the overlay back buffer: BGRA, premultiplied alpha, top-down rows.
type canvas struct {
	w, h int
	pix  []byte
}

type rgb struct{ r, g, b float64 }

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// blend composites a premultiplied colour (0..255 channels, alpha 0..1) at pixel offset i.
// add=true is additive light (fire, glow, lightning); otherwise normal "over".
func (c *canvas) blend(i int, r, g, b, a float64, add bool) {
	p := c.pix[i : i+4 : i+4]
	if add {
		p[0] = sat(float64(p[0]) + b)
		p[1] = sat(float64(p[1]) + g)
		p[2] = sat(float64(p[2]) + r)
		p[3] = sat(float64(p[3]) + a*255)
		return
	}
	k := 1 - a
	p[0] = sat(b + float64(p[0])*k)
	p[1] = sat(g + float64(p[1])*k)
	p[2] = sat(r + float64(p[2])*k)
	p[3] = sat(a*255 + float64(p[3])*k)
}

func sat(v float64) byte {
	if v >= 255 {
		return 255
	}
	if v <= 0 {
		return 0
	}
	return byte(v)
}

// bbox clips a rectangle to the canvas.
func (c *canvas) bbox(x0, y0, x1, y1 float64) (int, int, int, int) {
	return max(0, int(x0)), max(0, int(y0)), min(c.w, int(x1)+1), min(c.h, int(y1)+1)
}

// fill tints the whole screen (dark veil, lightning flash).
func (c *canvas) fill(col rgb, a float64) {
	if a <= 0 {
		return
	}
	r, g, b := col.r*a, col.g*a, col.b*a
	for i := 0; i < len(c.pix); i += 4 {
		c.blend(i, r, g, b, a, false)
	}
}

// glow draws a soft round blob, brightest at the centre.
func (c *canvas) glow(cx, cy, rad float64, col rgb, a float64, add bool) {
	if a <= 0.004 || rad < 0.5 {
		return
	}
	x0, y0, x1, y1 := c.bbox(cx-rad, cy-rad, cx+rad, cy+rad)
	inv := 1 / (rad * rad)
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		row := y * c.w * 4
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - cx
			d := (dx*dx + dy*dy) * inv
			if d >= 1 {
				continue
			}
			f := (1 - d) * (1 - d) * a
			c.blend(row+x*4, col.r*f, col.g*f, col.b*f, f, add)
		}
	}
}

// line draws a glowing stroke as a chain of blobs.
func (c *canvas) line(x0, y0, x1, y1, rad float64, col rgb, a float64, add bool) {
	n := max(1, int(math.Hypot(x1-x0, y1-y0)/math.Max(1, rad*0.35)))
	for k := 0; k <= n; k++ {
		t := float64(k) / float64(n)
		c.glow(x0+(x1-x0)*t, y0+(y1-y0)*t, rad, col, a, add)
	}
}

// ring draws a soft circle outline (shock waves).
func (c *canvas) ring(cx, cy, rad, width float64, col rgb, a float64) {
	if a <= 0.004 || rad <= 0 {
		return
	}
	outer := rad + width
	x0, y0, x1, y1 := c.bbox(cx-outer, cy-outer, cx+outer, cy+outer)
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		row := y * c.w * 4
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - cx
			d := math.Abs(math.Sqrt(dx*dx+dy*dy)-rad) / width
			if d >= 1 {
				continue
			}
			f := (1 - d*d) * a
			c.blend(row+x*4, col.r*f, col.g*f, col.b*f, f, true)
		}
	}
}

// quad draws a rotated solid rectangle (confetti, shards); sx squashes width for a 3D flip.
func (c *canvas) quad(cx, cy, hw, hh, rot float64, col rgb, a float64) {
	rr := math.Hypot(hw, hh)
	x0, y0, x1, y1 := c.bbox(cx-rr, cy-rr, cx+rr, cy+rr)
	cs, sn := math.Cos(rot), math.Sin(rot)
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		row := y * c.w * 4
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - cx
			u, v := dx*cs+dy*sn, -dx*sn+dy*cs
			if math.Abs(u) <= hw && math.Abs(v) <= hh {
				c.blend(row+x*4, col.r*a, col.g*a, col.b*a, a, false)
			}
		}
	}
}

// image draws sprite s centred at (cx,cy), `size` px wide, rotated, with bilinear sampling.
// keep (optional) receives normalised sprite coords u,v in [0,1] and decides which part is drawn.
func (c *canvas) image(s *sprite, cx, cy, size, rot, a float64, keep func(u, v float64) bool) {
	c.imageXY(s, cx, cy, size, size, rot, a, keep)
}

// imageXY is image with separate width and height: squash and stretch.
func (c *canvas) imageXY(s *sprite, cx, cy, sw, sh, rot, a float64, keep func(u, v float64) bool) {
	if a <= 0.004 || sw < 1 || sh < 1 || s.w < 2 {
		return
	}
	scaleX, scaleY := float64(s.w)/sw, float64(s.h)/sh
	half := math.Max(sw, sh) * 0.75
	x0, y0, x1, y1 := c.bbox(cx-half, cy-half, cx+half, cy+half)
	cs, sn := math.Cos(rot), math.Sin(rot)
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		row := y * c.w * 4
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - cx
			u := (dx*cs+dy*sn)*scaleX + float64(s.w)/2
			v := (-dx*sn+dy*cs)*scaleY + float64(s.h)/2
			if u < 0 || v < 0 || u >= float64(s.w-1) || v >= float64(s.h-1) {
				continue
			}
			if keep != nil && !keep(u/float64(s.w), v/float64(s.h)) {
				continue
			}
			r, g, b, al := s.sample(u, v)
			if al <= 0 {
				continue
			}
			c.blend(row+x*4, r*a, g*a, b*a, al/255*a, false)
		}
	}
}

func (s *sprite) sample(u, v float64) (r, g, b, a float64) {
	ix, iy := int(u), int(v)
	fx, fy := u-float64(ix), v-float64(iy)
	i := (iy*s.w + ix) * 4
	j := i + s.w*4
	w00, w10, w01, w11 := (1-fx)*(1-fy), fx*(1-fy), (1-fx)*fy, fx*fy
	p := s.pix
	ch := func(k int) float64 {
		return float64(p[i+k])*w00 + float64(p[i+4+k])*w10 + float64(p[j+k])*w01 + float64(p[j+4+k])*w11
	}
	return ch(0), ch(1), ch(2), ch(3)
}
