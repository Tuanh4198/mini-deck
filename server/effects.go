package main

import (
	"math"
	"math/rand/v2"
)

// effect is one reaction playing on the overlay. step advances time and reports whether it is still alive.
type effect interface {
	step(dt float64) bool
	draw(c *canvas)
}

var effectMakers = map[string]func(w, h int) effect{
	"rocket":     newRocket,
	"heartbreak": newHeartbreak,
	"lightning":  newLightning,
	"confetti":   newConfetti,
}

// ---------- shared particles ----------

type particleKind int

const (
	pFire particleKind = iota
	pSmoke
	pSpark
	pPiece
	pShard
)

type particle struct {
	kind            particleKind
	x, y, vx, vy    float64
	age, life, size float64
	rot, spin, flip float64
	col             rgb
}

type particles struct {
	list    []particle
	gravity float64
	drag    float64
}

func (ps *particles) step(dt float64) {
	out := ps.list[:0]
	for _, p := range ps.list {
		p.age += dt
		if p.age >= p.life {
			continue
		}
		switch p.kind {
		case pPiece: // confetti: heavy air drag, sways while falling
			p.vx -= p.vx * 2.2 * dt
			p.vy += (ps.gravity*0.35 - p.vy*2.2) * dt
			p.x += math.Sin(p.age*3+p.flip) * 40 * dt
		case pSmoke:
			p.vx -= p.vx * 1.6 * dt
			p.vy -= p.vy*1.6*dt + 30*dt
		default:
			p.vy += ps.gravity * dt
			p.vx -= p.vx * ps.drag * dt
			p.vy -= p.vy * ps.drag * dt
		}
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.rot += p.spin * dt
		out = append(out, p)
	}
	ps.list = out
}

func (ps *particles) draw(c *canvas, s float64) {
	for _, p := range ps.list {
		k := p.age / p.life
		switch p.kind {
		case pFire: // white-hot core cooling to orange then red
			col := mix3(rgb{255, 250, 220}, rgb{255, 150, 30}, rgb{200, 40, 10}, k)
			c.glow(p.x, p.y, p.size*(1-k*0.6), col, (1-k)*0.9, true)
		case pSmoke:
			c.glow(p.x, p.y, p.size*(0.5+k*1.4), p.col, (1-k)*0.28, false)
		case pSpark:
			c.glow(p.x, p.y, p.size*(1-k), p.col, (1 - k), true)
		case pPiece:
			fade := clamp01((p.life - p.age) / 0.6)
			flip := math.Abs(math.Cos(p.age*p.spin*0.6 + p.flip))
			c.quad(p.x, p.y, p.size*(0.25+0.75*flip), p.size*1.7, p.rot, shade(p.col, 0.7+0.3*flip), fade)
		case pShard:
			c.quad(p.x, p.y, p.size, p.size*0.6, p.rot, p.col, 1-k*k)
		}
	}
	_ = s
}

func (ps *particles) alive() bool { return len(ps.list) > 0 }

// ---------- helpers ----------

func rnd(a, b float64) float64 { return a + rand.Float64()*(b-a) }

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func mix(a, b rgb, t float64) rgb {
	return rgb{lerp(a.r, b.r, t), lerp(a.g, b.g, t), lerp(a.b, b.b, t)}
}

func mix3(a, b, c rgb, t float64) rgb {
	if t < 0.5 {
		return mix(a, b, t*2)
	}
	return mix(b, c, t*2-1)
}

func shade(c rgb, k float64) rgb { return rgb{c.r * k, c.g * k, c.b * k} }

// easeOutBack overshoots a little then settles: the "pop" of something appearing.
func easeOutBack(t float64) float64 {
	t = clamp01(t)
	const c1 = 1.9
	return 1 + (c1+1)*math.Pow(t-1, 3) + c1*math.Pow(t-1, 2)
}

func easeOut(t float64) float64 { t = clamp01(t); return 1 - (1-t)*(1-t) }

// window returns 0→1 over [a,b], clamped.
func window(t, a, b float64) float64 { return clamp01((t - a) / (b - a)) }

// ---------- 🚀 rocket ----------

type rocket struct {
	t, s, w, h       float64
	x, y, x0, y0     float64
	dirX, dirY       float64
	exited           bool
	exitX, exitY, eT float64
	fx               particles
}

func newRocket(w, h int) effect {
	s := float64(h) / 1080
	r := &rocket{s: s, w: float64(w), h: float64(h), x0: float64(w) * 0.22, y0: float64(h) * 0.86}
	r.dirX, r.dirY = math.Cos(-math.Pi/4), math.Sin(-math.Pi/4)
	r.fx = particles{gravity: -60 * s, drag: 1.2}
	return r
}

const (
	rocketRise   = 0.45 // slides up into view
	rocketIgnite = 0.95 // shakes on the pad, then lifts off
)

func (r *rocket) step(dt float64) bool {
	r.t += dt
	s := r.s
	switch {
	case r.t < rocketRise:
		r.x, r.y = r.x0, lerp(r.h+200*s, r.y0, easeOut(r.t/rocketRise))
	case r.t < rocketIgnite:
		r.x, r.y = r.x0+rnd(-3, 3)*s, r.y0+rnd(-3, 3)*s
	default:
		tt := r.t - rocketIgnite
		d := 0.5 * 2600 * s * tt * tt
		r.x, r.y = r.x0+r.dirX*d, r.y0+r.dirY*d
	}
	if !r.exited && (r.y < -150*s || r.x > r.w+150*s) {
		r.exited, r.eT = true, r.t
		r.exitX, r.exitY = math.Min(r.x, r.w-40*s), math.Max(r.y, 40*s)
	}
	if !r.exited {
		r.emit(dt)
	}
	r.fx.step(dt)
	return !r.exited || r.fx.alive() || r.t-r.eT < 0.6
}

func (r *rocket) emit(dt float64) {
	s := r.s
	tx, ty := r.x-r.dirX*70*s, r.y-r.dirY*70*s
	power := 0.35
	if r.t > rocketIgnite {
		power = 1
	} else if r.t > rocketRise {
		power = 0.6
	}
	for i := 0; i < int(420*power*dt*60/60)+3; i++ {
		sp := rnd(250, 650) * s * power
		a := math.Atan2(-r.dirY, -r.dirX) + rnd(-0.35, 0.35)
		r.fx.list = append(r.fx.list, particle{kind: pFire, x: tx + rnd(-6, 6)*s, y: ty + rnd(-6, 6)*s,
			vx: math.Cos(a) * sp, vy: math.Sin(a) * sp, life: rnd(0.18, 0.42), size: rnd(14, 26) * s})
	}
	smoke := 2
	if r.t < rocketIgnite && r.t > rocketRise {
		smoke = 5 // launch-pad cloud rolls out sideways
	}
	for i := 0; i < smoke; i++ {
		vx := rnd(-120, 120) * s
		if r.t < rocketIgnite {
			vx = rnd(-420, 420) * s
		}
		g := rnd(150, 200)
		r.fx.list = append(r.fx.list, particle{kind: pSmoke, x: tx + rnd(-10, 10)*s, y: ty + rnd(-6, 6)*s,
			vx: vx, vy: rnd(-40, 60) * s, life: rnd(1.1, 1.9), size: rnd(26, 46) * s, col: rgb{g, g, g + 8}})
	}
}

func (r *rocket) draw(c *canvas) {
	s := r.s
	r.fx.draw(c, s)
	if !r.exited {
		wob := math.Sin(r.t*18) * 0.03
		c.glow(r.x-r.dirX*60*s, r.y-r.dirY*60*s, 90*s, rgb{255, 160, 60}, 0.35, true)
		c.image(spr("rocket"), r.x, r.y, 170*s, wob, 1, nil)
		return
	}
	k := (r.t - r.eT) / 0.6 // flash where it left the screen
	c.glow(r.exitX, r.exitY, 260*s*(0.6+k), rgb{255, 230, 160}, (1-k)*0.9, true)
}

// ---------- 💔 heart break ----------

type heartbreak struct {
	t, s, cx, cy           float64
	fx                     particles
	broke                  bool
	lx, ly, lvx, lvy, lrot float64
	rx, ry, rvx, rvy, rrot float64
}

func newHeartbreak(w, h int) effect {
	s := float64(h) / 1080
	return &heartbreak{s: s, cx: float64(w) / 2, cy: float64(h) * 0.45, fx: particles{gravity: 1500 * s, drag: 0.4}}
}

const (
	heartBeat  = 0.35
	heartCrack = 1.15
	heartSplit = 1.45
	heartEnd   = 3.2
)

// crack is the zigzag split line: sprite u (0..1) for a given v (0..1).
func crack(v float64) float64 {
	knots := []float64{0.50, 0.53, 0.45, 0.56, 0.44, 0.54, 0.50}
	f := clamp01(v) * float64(len(knots)-1)
	i := min(int(f), len(knots)-2)
	return lerp(knots[i], knots[i+1], f-float64(i))
}

func (hb *heartbreak) step(dt float64) bool {
	hb.t += dt
	s := hb.s
	if !hb.broke && hb.t >= heartSplit {
		hb.broke = true
		hb.lx, hb.ly, hb.lvx, hb.lvy = hb.cx-6*s, hb.cy, -260*s, -380*s
		hb.rx, hb.ry, hb.rvx, hb.rvy = hb.cx+6*s, hb.cy, 260*s, -330*s
		for i := 0; i < 34; i++ {
			a := rnd(0, 2*math.Pi)
			sp := rnd(250, 900) * s
			col := []rgb{{235, 40, 60}, {255, 90, 110}, {180, 20, 40}, {255, 200, 210}}[rand.IntN(4)]
			hb.fx.list = append(hb.fx.list, particle{kind: pShard, x: hb.cx + rnd(-20, 20)*s, y: hb.cy + rnd(-60, 60)*s,
				vx: math.Cos(a) * sp, vy: math.Sin(a)*sp - 300*s, life: rnd(0.9, 1.6), size: rnd(5, 12) * s,
				rot: rnd(0, 6), spin: rnd(-14, 14), col: col})
		}
	}
	if hb.broke {
		g := 1700 * s
		hb.lvy += g * dt
		hb.rvy += g * dt
		hb.lx, hb.ly, hb.lrot = hb.lx+hb.lvx*dt, hb.ly+hb.lvy*dt, hb.lrot-2.4*dt
		hb.rx, hb.ry, hb.rrot = hb.rx+hb.rvx*dt, hb.ry+hb.rvy*dt, hb.rrot+2.1*dt
	}
	hb.fx.step(dt)
	return hb.t < heartEnd
}

func (hb *heartbreak) draw(c *canvas) {
	s, t := hb.s, hb.t
	size := 300 * s
	heart := spr("heart")
	if !hb.broke {
		sc := easeOutBack(t / heartBeat)
		for _, beat := range []float64{0.55, 0.85} { // two heartbeats
			sc += 0.13 * math.Exp(-math.Pow((t-beat)/0.06, 2))
		}
		jx := 0.0
		if t > heartCrack {
			jx = rnd(-4, 4) * s // trembles as it cracks
		}
		c.glow(hb.cx, hb.cy, size*0.9*sc, rgb{255, 40, 80}, 0.35, true)
		c.image(heart, hb.cx+jx, hb.cy, size*sc, 0, 1, nil)
		if t > heartCrack { // crack runs top to bottom, glowing white
			k := window(t, heartCrack, heartSplit-0.05)
			prevX, prevY := 0.0, 0.0
			for i := 0; i <= 24; i++ {
				v := 0.18 + 0.66*float64(i)/24
				if v > 0.18+0.66*k {
					break
				}
				x := hb.cx + jx + (crack(v)-0.5)*size
				y := hb.cy + (v-0.5)*size
				if i > 0 {
					c.line(prevX, prevY, x, y, 3.5*s, rgb{255, 255, 255}, 0.9, true)
				}
				prevX, prevY = x, y
			}
		}
		return
	}
	fade := 1 - window(t, 2.4, heartEnd)
	flash := 1 - window(t, heartSplit, heartSplit+0.25)
	c.glow(hb.cx, hb.cy, size*1.1, rgb{255, 120, 140}, flash*0.8, true)
	c.image(heart, hb.lx, hb.ly, size, hb.lrot, fade, func(u, v float64) bool { return u < crack(v) })
	c.image(heart, hb.rx, hb.ry, size, hb.rrot, fade, func(u, v float64) bool { return u >= crack(v) })
	hb.fx.draw(c, s)
}

// ---------- ⚡ lightning ----------

type seg struct{ x0, y0, x1, y1, w float64 }

type lightning struct {
	t, s, w, h float64
	ix, iy     float64
	bolt       []seg
	strikes    []float64
	fx         particles
	sparked    []bool
}

func newLightning(w, h int) effect {
	s := float64(h) / 1080
	l := &lightning{s: s, w: float64(w), h: float64(h), ix: float64(w) * rnd(0.4, 0.6), iy: float64(h) * 0.8,
		strikes: []float64{0.28, 0.62}, fx: particles{gravity: 1800 * s, drag: 0.6}}
	l.sparked = make([]bool, len(l.strikes))
	l.bolt = l.makeBolt()
	return l
}

const lightningEnd = 2.3

// makeBolt builds a jagged main channel by midpoint displacement, plus a few forks.
func (l *lightning) makeBolt() []seg {
	s := l.s
	var out []seg
	var split func(x0, y0, x1, y1, off, w float64, depth int)
	split = func(x0, y0, x1, y1, off, w float64, depth int) {
		if depth == 0 {
			out = append(out, seg{x0, y0, x1, y1, w})
			return
		}
		mx, my := (x0+x1)/2+rnd(-off, off), (y0+y1)/2+rnd(-off, off)*0.3
		split(x0, y0, mx, my, off/2, w, depth-1)
		split(mx, my, x1, y1, off/2, w, depth-1)
		if depth >= 3 && rand.Float64() < 0.35 { // fork
			fx, fy := mx+rnd(-220, 220)*s, my+rnd(120, 260)*s
			split(mx, my, fx, fy, off/3, w*0.45, depth-2)
		}
	}
	split(l.ix+rnd(-260, 260)*s, -20, l.ix, l.iy, 200*s, 1, 7)
	return out
}

func (l *lightning) step(dt float64) bool {
	l.t += dt
	s := l.s
	for i, st := range l.strikes {
		if !l.sparked[i] && l.t >= st {
			l.sparked[i] = true
			if i > 0 {
				l.bolt = l.makeBolt()
			}
			for k := 0; k < 60; k++ {
				a := rnd(-math.Pi, 0)
				sp := rnd(300, 1100) * s
				l.fx.list = append(l.fx.list, particle{kind: pSpark, x: l.ix, y: l.iy, vx: math.Cos(a) * sp,
					vy: math.Sin(a) * sp, life: rnd(0.35, 0.9), size: rnd(5, 10) * s, col: rgb{255, 240, 170}})
			}
		}
	}
	l.fx.step(dt)
	return l.t < lightningEnd
}

func (l *lightning) draw(c *canvas) {
	s, t := l.s, l.t
	veil := 0.5 * window(t, 0, 0.18) * (1 - window(t, 1.5, lightningEnd))
	c.fill(rgb{4, 6, 20}, veil)
	for _, st := range l.strikes {
		dt := t - st
		if dt < 0 || dt > 0.45 {
			continue
		}
		c.fill(rgb{235, 240, 255}, 0.55*math.Exp(-dt*22)) // white flash
		a := math.Exp(-dt * 7)
		if dt < 0.12 {
			a *= rnd(0.55, 1) // flicker
		}
		for _, g := range l.bolt {
			c.line(g.x0, g.y0, g.x1, g.y1, 26*s*g.w, rgb{110, 150, 255}, 0.10*a, true)
		}
		for _, g := range l.bolt {
			c.line(g.x0, g.y0, g.x1, g.y1, 4.5*s*math.Max(g.w, 0.5), rgb{255, 255, 255}, a, true)
		}
		c.glow(l.ix, l.iy, 200*s, rgb{160, 190, 255}, a*0.8, true)
	}
	if t > l.strikes[0] { // ⚡ badge pops where it hit
		k := t - l.strikes[0]
		sc := easeOutBack(k / 0.35)
		fade := 1 - window(t, 1.6, lightningEnd)
		c.glow(l.ix, l.iy-130*s, 170*s*sc, rgb{255, 210, 60}, 0.45*fade, true)
		c.image(spr("bolt"), l.ix, l.iy-130*s, 210*s*sc, math.Sin(k*20)*0.06*math.Exp(-k*3), fade, nil)
	}
	l.fx.draw(c, s)
}

// ---------- 🎉 confetti ----------

type confetti struct {
	t, s, w, h float64
	fired      bool
	fx         particles
}

func newConfetti(w, h int) effect {
	s := float64(h) / 1080
	return &confetti{s: s, w: float64(w), h: float64(h), fx: particles{gravity: 1500 * s}}
}

const (
	confettiFire = 0.22
	confettiEnd  = 4.2
)

var confettiColors = []rgb{{255, 82, 82}, {255, 196, 0}, {64, 196, 255}, {105, 240, 174}, {224, 64, 251}, {255, 145, 0}, {255, 255, 255}}

func (cf *confetti) step(dt float64) bool {
	cf.t += dt
	s := cf.s
	if !cf.fired && cf.t >= confettiFire {
		cf.fired = true
		for side := -1.0; side <= 1; side += 2 {
			ox := cf.w/2 - side*cf.w*0.44
			oy := cf.h * 0.92
			for i := 0; i < 130; i++ {
				a := -math.Pi/2 + side*rnd(0.12, 0.55) // up and inward
				sp := rnd(1300, 2300) * s
				cf.fx.list = append(cf.fx.list, particle{kind: pPiece, x: ox, y: oy, vx: math.Cos(a) * sp, vy: math.Sin(a) * sp,
					life: rnd(2.6, 3.8), size: rnd(5, 8) * s, rot: rnd(0, 6), spin: rnd(-9, 9), flip: rnd(0, 6),
					col: confettiColors[rand.IntN(len(confettiColors))]})
			}
			for i := 0; i < 26; i++ {
				a := -math.Pi/2 + side*rnd(0, 0.7)
				sp := rnd(300, 900) * s
				cf.fx.list = append(cf.fx.list, particle{kind: pSpark, x: ox, y: oy, vx: math.Cos(a) * sp, vy: math.Sin(a) * sp,
					life: rnd(0.3, 0.6), size: rnd(6, 12) * s, col: rgb{255, 230, 150}})
			}
		}
	}
	cf.fx.step(dt)
	return cf.t < confettiEnd
}

func (cf *confetti) draw(c *canvas) {
	s, t := cf.s, cf.t
	fade := 1 - window(t, 2.6, 3.2)
	for side := -1.0; side <= 1; side += 2 {
		x := cf.w/2 - side*cf.w*0.44
		y := cf.h * 0.9
		sc := easeOutBack(t / 0.3)
		recoil := 18 * s * math.Exp(-math.Pow((t-confettiFire-0.05)/0.08, 2))
		rot := side * 0.15
		img := spr("popper") // aims up-right: the left corner
		if side < 0 {
			img = spr("popper_m") // mirrored for the right corner
		}
		c.image(img, x+side*recoil, y+recoil, 170*s*sc, rot, fade, nil)
		if t > confettiFire && t < confettiFire+0.3 {
			k := (t - confettiFire) / 0.3
			c.glow(x+side*-60*s, y-70*s, 150*s*(0.5+k), rgb{255, 220, 140}, (1-k)*0.8, true)
		}
	}
	cf.fx.draw(c, s)
}
