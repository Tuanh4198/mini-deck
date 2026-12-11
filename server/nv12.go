package main

import "sync"

// BGRA → NV12 (BT.601 limited range, what Android decoders assume), split across a few cores.

const convertWorkers = 4

func toNV12(dst, src []byte, pitch, w, h int) {
	uv := dst[w*h:]
	rows := (h/2 + convertWorkers - 1) / convertWorkers
	var wg sync.WaitGroup
	for k := 0; k < convertWorkers; k++ {
		y0, y1 := k*rows*2, min((k+1)*rows*2, h)
		if y0 >= y1 {
			break
		}
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			for y := y0; y < y1; y += 2 {
				convertRowPair(dst[y*w:], dst[(y+1)*w:], uv[(y/2)*w:], src[y*pitch:], src[(y+1)*pitch:], w)
			}
		}(y0, y1)
	}
	wg.Wait()
}

func convertRowPair(y0, y1, uv, s0, s1 []byte, w int) {
	for x := 0; x < w; x += 2 {
		i := x * 4
		b0, g0, r0 := int(s0[i]), int(s0[i+1]), int(s0[i+2])
		b1, g1, r1 := int(s0[i+4]), int(s0[i+5]), int(s0[i+6])
		b2, g2, r2 := int(s1[i]), int(s1[i+1]), int(s1[i+2])
		b3, g3, r3 := int(s1[i+4]), int(s1[i+5]), int(s1[i+6])
		y0[x] = luma(r0, g0, b0)
		y0[x+1] = luma(r1, g1, b1)
		y1[x] = luma(r2, g2, b2)
		y1[x+1] = luma(r3, g3, b3)
		r, g, b := (r0+r1+r2+r3)>>2, (g0+g1+g2+g3)>>2, (b0+b1+b2+b3)>>2
		uv[x] = byte((-38*r-74*g+112*b+128)>>8 + 128)
		uv[x+1] = byte((112*r-94*g-18*b+128)>>8 + 128)
	}
}

func luma(r, g, b int) byte { return byte((66*r+129*g+25*b+128)>>8 + 16) }

// pointerShape is a 12x19 arrow: 1 = white fill, 2 = dark outline.
var pointerShape = [...]string{
	"2",
	"22",
	"212",
	"2112",
	"21112",
	"211112",
	"2111112",
	"21111112",
	"211111112",
	"2111111112",
	"21111111112",
	"211111222222",
	"2112112",
	"212 2112",
	"22  2112",
	"2    2112",
	"     2112",
	"      22",
}

const pointerScale = 2 // the phone shows the 1560-px screen on ~14 cm: a 1x arrow is too small

// drawPointer stamps an arrow at (px,py): Desktop Duplication delivers the image without the cursor.
func drawPointer(nv12 []byte, w, h, px, py int) {
	uv := nv12[w*h:]
	for dy, row := range pointerShape {
		for dx, c := range row {
			if c == ' ' {
				continue
			}
			v := byte(235)
			if c == '2' {
				v = 16
			}
			for sy := 0; sy < pointerScale; sy++ {
				for sx := 0; sx < pointerScale; sx++ {
					x, y := px+dx*pointerScale+sx, py+dy*pointerScale+sy
					if x < 0 || y < 0 || x >= w || y >= h {
						continue
					}
					nv12[y*w+x] = v
					uv[(y/2)*w+x&^1], uv[(y/2)*w+x|1] = 128, 128
				}
			}
		}
	}
}
