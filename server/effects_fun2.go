package main

import (
	"math"
	"math/rand/v2"
)

// Fourth row of reactions.

func init() {
	for name, mk := range map[string]func(w, h int) effect{
		"cold": newCold, "angry": newAngry, "kiss": newKiss, "cheers": newCheers, "snail": newSnail, "vomit": newVomit,
	} {
		effectMakers[name] = mk
	}
}

// ---------- 🥶 freezing: blue chill, snow, teeth-chattering shiver ----------

func newCold(w, h int) effect {
	e := newScripted(w, h, 3.6)
	type flake struct{ x0, t0, v, amp, size float64 }
	flakes := make([]flake, 140)
	for i := range flakes {
		flakes[i] = flake{rnd(0, e.w), rnd(0, 1.6), rnd(140, 320) * e.s, rnd(20, 60) * e.s, rnd(3, 8) * e.s}
	}
	cx, cy := e.w/2, e.h*0.5
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.6)
		c.fill(rgb{60, 120, 200}, 0.22*window(t, 0, 0.4)*f)
		for _, fl := range flakes {
			tt := t - fl.t0
			if tt < 0 {
				continue
			}
			c.glow(fl.x0+math.Sin(tt*2+fl.x0)*fl.amp, -10*s+fl.v*tt, fl.size, white, 0.9*f, false)
		}
		size := 300 * s * easeOutBack(t/0.35)
		c.glow(cx, cy, size*0.8, rgb{150, 210, 255}, 0.35*f, true)
		c.image(spr("cold"), cx+rnd(-1, 1)*7*s, cy+rnd(-1, 1)*3*s, size, rnd(-0.03, 0.03), f, nil)
	}
	return e
}

// ---------- 🤬 fuming: red pulses, violent shaking, steam from the ears ----------

func newAngry(w, h int) effect {
	e := newScripted(w, h, 3.0)
	cx, cy, size := e.w/2, e.h*0.52, 300*e.s
	e.fx.gravity = -300 * e.s
	e.tick = func(e *scripted, dt float64) {
		if e.t > 0.4 && e.t < 2.3 && rand.Float64() < dt*30 {
			for _, side := range []float64{-1, 1} {
				a := -math.Pi/2 + side*0.7
				e.burst(1, pSmoke, cx+side*size*0.45, cy-size*0.15, a-0.2, a+0.2, 250, 500, 0.6, 1.0, 16, 28, rgb{235, 235, 240})
			}
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.5)
		beat := 0.5 + 0.5*math.Sin(t*14)
		c.fill(rgb{200, 0, 0}, 0.18*beat*window(t, 0.2, 0.5)*f)
		c.glow(cx, cy, size*0.95, rgb{255, 40, 20}, (0.3+0.3*beat)*f, true)
		e.fx.draw(c, s)
		shake := 13 * s * window(t, 0.3, 0.6)
		sz := size * easeOutBack(t/0.3) * (1 + 0.05*beat)
		c.image(spr("angry"), cx+rnd(-1, 1)*shake, cy+rnd(-1, 1)*shake, sz, rnd(-0.05, 0.05)*window(t, 0.3, 0.6), f, nil)
	}
	return e
}

// ---------- 😘 blowing kisses: lipstick marks stamp all over the screen ----------

func newKiss(w, h int) effect {
	e := newScripted(w, h, 3.8)
	fx, fy := e.w*0.18, e.h*0.6
	type mark struct{ t0, x, y, rot, size float64 }
	marks := make([]mark, 7)
	for i := range marks {
		marks[i] = mark{0.5 + float64(i)*0.22, rnd(0.35, 0.92) * e.w, rnd(0.12, 0.8) * e.h, rnd(-0.5, 0.5), rnd(130, 200) * e.s}
	}
	const flight = 0.3
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.6)
		pucker := pulse(math.Mod(t, 0.22), 0.05, 0.04) * window(t, 0.45, 0.5) * (1 - window(t, 2.1, 2.2))
		c.image(spr("kissface"), fx, fy, 250*s*easeOutBack(t/0.35)*(1+0.1*pucker), 0, f, nil)
		for _, m := range marks {
			tt := t - m.t0
			if tt < 0 {
				continue
			}
			if tt < flight { // flies from the lips, growing
				k := tt / flight
				x, y := lerp(fx+90*s, m.x, k), lerp(fy, m.y, k)-math.Sin(k*math.Pi)*80*s
				c.image(spr("kiss"), x, y, m.size*(0.3+0.9*k), m.rot*k, f, nil)
				continue
			}
			d := tt - flight // smack: overshoot then settle
			c.image(spr("kiss"), m.x, m.y, m.size*(1+0.35*math.Exp(-d*12)), m.rot, f, nil)
			if d < 0.35 {
				c.ring(m.x, m.y, 40*s+d*400*s, 6*s, rgb{255, 90, 150}, (1-d/0.35)*0.7)
			}
		}
	}
	return e
}

// ---------- 🍻 two mugs slide in and clink, foam flies ----------

func newCheers(w, h int) effect {
	e := newScripted(w, h, 3.0)
	cx, cy, size := e.w/2, e.h*0.55, 260*e.s
	clinks := []float64{0.75, 1.3}
	foam := []rgb{{255, 255, 250}, {255, 240, 200}, {255, 205, 90}}
	e.tick = func(e *scripted, dt float64) {
		for i, tc := range clinks {
			if e.at(string(rune('a'+i)), tc) {
				e.burst(40, pShard, cx, cy-size*0.4, -math.Pi*0.95, -math.Pi*0.05, 300, 800, 0.6, 1.1, 5, 10, foam...)
				e.burst(14, pSpark, cx, cy-size*0.2, 0, 2*math.Pi, 300, 700, 0.3, 0.5, 4, 8, gold, white)
			}
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.5)
		gap := lerp(e.w*0.6, size*0.46, easeOut(t/0.7)) // distance from centre to each mug
		tilt := 0.0
		for _, tc := range clinks {
			tilt += 0.35 * pulse(t, tc, 0.08)
			gap += 40 * s * math.Max(0, pulse(t, tc+0.12, 0.1)) // bounce apart after each clink
			if d := t - tc; d > 0 && d < 0.4 {
				c.ring(cx, cy-size*0.25, 60*s+d*700*s, 10*s, gold, (1-d/0.4)*0.8)
			}
		}
		e.fx.draw(c, s)
		c.image(spr("beer_m"), cx-gap, cy, size, 0.15+tilt, f, nil)
		c.image(spr("beer"), cx+gap, cy, size, -0.15-tilt, f, nil)
	}
	return e
}

// ---------- 🐌 a snail crawls by, painfully slowly, leaving a shiny trail ----------

func newSnail(w, h int) effect {
	e := newScripted(w, h, 4.5)
	size := 180 * e.s
	ground := e.h*0.86 - size/2
	x0 := e.w + size
	pos := func(t float64) float64 { return x0 - t*130*e.s - math.Max(0, t-3.6)*900*e.s } // gives up and zooms off
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.4)
		x := pos(t)
		for xx := x + size*0.3; xx < x0; xx += 6 * s { // slime trail with a sliding glint
			glint := pulse(math.Mod(t*600*s+xx, 300*s), 150*s, 20*s)
			c.glow(xx, ground+size*0.42, 7*s, rgb{190, 230, 255}, (0.4+0.6*glint)*f, true)
		}
		stretch := 0.06 * math.Sin(t*5)
		c.imageXY(spr("snail"), x, ground, size*(1+stretch), size*(1-stretch), 0, f, nil)
		if t > 3.4 && t < 3.9 { // sweat drop before the dash
			c.glow(x-size*0.1, ground-size*0.55+(t-3.4)*60*s, 9*s, rgb{120, 200, 255}, 0.9, false)
		}
	}
	return e
}

// ---------- 🤮 rainbow vomit ----------

var rainbow = []rgb{{255, 60, 60}, {255, 150, 30}, {255, 230, 40}, {80, 210, 80}, {60, 150, 255}, {150, 90, 230}}

func newVomit(w, h int) effect {
	e := newScripted(w, h, 3.4)
	cx, cy, size := e.w*0.38, e.h*0.32, 260*e.s
	e.fx.gravity, e.fx.drag = 1400*e.s, 0
	e.tick = func(e *scripted, dt float64) {
		if e.t < 0.45 || e.t > 2.2 {
			return
		}
		sway := math.Sin(e.t*5) * 0.12
		for b, col := range rainbow { // one stream per colour band, side by side
			a := -0.35 + sway + float64(b)*0.025
			v := 900 * e.s
			e.fx.list = append(e.fx.list, particle{kind: pSpark, x: cx + 30*e.s, y: cy + size*0.3,
				vx: math.Cos(a) * v, vy: math.Sin(a)*v + float64(b)*25*e.s, life: 1.2, size: 16 * e.s, col: col})
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t, f := e.s, e.t, e.fade(0.5)
		heave := 0.0
		if t > 0.2 && t < 0.45 {
			heave = math.Sin((t-0.2)/0.25*math.Pi) * 0.15
		}
		e.fx.draw(c, s)
		sz := size * easeOutBack(t/0.25)
		c.imageXY(spr("vomit"), cx+rnd(-2, 2)*s, cy, sz*(1+heave), sz*(1-heave), 0.1+math.Sin(t*5)*0.05, f, nil)
	}
	return e
}
