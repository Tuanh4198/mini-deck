package main

import (
	"math"
	"math/rand/v2"
)

// The funny reactions. Each is a "scripted" effect: a paint function of time plus shared particles.

func init() {
	for name, mk := range map[string]func(w, h int) effect{
		"laugh": newLaugh, "poop": newPoop, "clown": newClown, "chicken": newChicken,
		"ghost": newGhost, "mindblown": newMindblown, "sleep": newSleep, "money": newMoney,
		"monkey": newMonkey, "fire": newFire, "clap": newClap, "fireworks": newFireworks,
		"hundred": newHundred, "scream": newScream,
	} {
		effectMakers[name] = mk
	}
}

type scripted struct {
	t, dur, s, w, h float64
	fx              particles
	once            map[string]bool
	tick            func(e *scripted, dt float64)
	paint           func(e *scripted, c *canvas)
}

func newScripted(w, h int, dur float64) *scripted {
	s := float64(h) / 1080
	return &scripted{dur: dur, s: s, w: float64(w), h: float64(h), once: map[string]bool{},
		fx: particles{gravity: 1500 * s, drag: 0.5}}
}

func (e *scripted) step(dt float64) bool {
	e.t += dt
	if e.tick != nil {
		e.tick(e, dt)
	}
	e.fx.step(dt)
	return e.t < e.dur
}

func (e *scripted) draw(c *canvas) { e.paint(e, c) }

// at reports true exactly once, the first frame t passes `when` (for one-off bursts).
func (e *scripted) at(key string, when float64) bool {
	if e.t < when || e.once[key] {
		return false
	}
	e.once[key] = true
	return true
}

func (e *scripted) fade(length float64) float64 { return 1 - window(e.t, e.dur-length, e.dur) }

// spring goes 0 → 1 with a bouncy overshoot.
func spring(t, freq, damp float64) float64 {
	if t <= 0 {
		return 0
	}
	return 1 - math.Exp(-damp*t)*math.Cos(freq*t)
}

func pulse(t, at, width float64) float64 { return math.Exp(-math.Pow((t-at)/width, 2)) }

// burst throws n particles of one kind out of a point.
func (e *scripted) burst(n int, kind particleKind, x, y, a0, a1, v0, v1, life0, life1, size0, size1 float64, cols ...rgb) {
	s := e.s
	for i := 0; i < n; i++ {
		a := rnd(a0, a1)
		v := rnd(v0, v1) * s
		e.fx.list = append(e.fx.list, particle{kind: kind, x: x, y: y, vx: math.Cos(a) * v, vy: math.Sin(a) * v,
			life: rnd(life0, life1), size: rnd(size0, size1) * s, rot: rnd(0, 6), spin: rnd(-10, 10), flip: rnd(0, 6),
			col: cols[rand.IntN(len(cols))]})
	}
}

var (
	white  = rgb{255, 255, 255}
	gold   = rgb{255, 210, 80}
	orange = rgb{255, 150, 40}
	smoke  = rgb{170, 170, 180}
)

// ---------- 😂 laughing faces bounce up and roll around ----------

func newLaugh(w, h int) effect {
	e := newScripted(w, h, 3.2)
	type face struct{ t0, x0, vx, vy, spin, size float64 }
	faces := make([]face, 11)
	for i := range faces {
		faces[i] = face{float64(i) * 0.11, rnd(0.08, 0.92) * e.w, rnd(-260, 260) * e.s, rnd(1150, 1550) * e.s, rnd(-5, 5), rnd(110, 180) * e.s}
	}
	g := 1700 * e.s
	e.paint = func(e *scripted, c *canvas) {
		for _, f := range faces {
			tt := e.t - f.t0
			if tt < 0 {
				continue
			}
			x := f.x0 + f.vx*tt
			y := e.h + f.size - f.vy*tt + 0.5*g*tt*tt
			jig := 0.07 * math.Sin(tt*42) // shaking with laughter
			c.imageXY(spr("laugh"), x, y, f.size*(1+jig), f.size*(1-jig), f.spin*tt+0.25*math.Sin(tt*26), 1, nil)
		}
	}
	return e
}

// ---------- 💩 poop drops, splats, flies buzz around, stink rises ----------

func newPoop(w, h int) effect {
	e := newScripted(w, h, 4.0)
	const land = 0.55
	cx, floor, size := e.w/2, e.h*0.8, 210*e.s
	brown := []rgb{{120, 72, 30}, {150, 95, 40}, {95, 55, 20}}
	e.tick = func(e *scripted, dt float64) {
		if e.at("splat", land) {
			e.burst(28, pShard, cx, floor, -math.Pi*0.95, -math.Pi*0.05, 300, 900, 0.6, 1.1, 5, 11, brown...)
			e.burst(10, pSmoke, cx, floor, -math.Pi, 0, 80, 260, 0.7, 1.1, 18, 30, rgb{150, 120, 90})
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t, fade := e.s, e.t, e.fade(0.5)
		if t < land {
			k := t / land
			c.image(spr("poop"), cx, lerp(-size, floor-size/2, k*k), size, t*7, 1, nil)
			return
		}
		ti := t - land
		k := math.Exp(-6*ti) * math.Cos(18*ti)
		sx, sy := 1+0.45*k, 1-0.45*k
		cy := floor - size*sy/2
		for i := 0; i < 3; i++ { // stink lines
			base := cx + float64(i-1)*60*s
			for j := 0; j < 14; j++ {
				y := floor - size*0.95 - float64(j)*12*s - math.Mod(ti*90*s, 12*s)
				x := base + math.Sin(float64(j)*0.6+ti*6+float64(i))*12*s
				c.glow(x, y, 8*s, rgb{130, 210, 80}, 0.22*(1-float64(j)/14)*window(ti, 0.3, 0.8)*fade, false)
			}
		}
		c.imageXY(spr("poop"), cx, cy, size*sx, size*sy, 0, fade, nil)
		e.fx.draw(c, s)
		for i := 0; i < 3; i++ { // flies
			fi := float64(i)
			a := ti*(5+fi) + fi*2.1
			x := cx + math.Cos(a)*170*s + math.Sin(ti*31+fi)*8*s
			y := floor - size*0.6 + math.Sin(a)*80*s + math.Cos(ti*27+fi)*8*s
			c.image(spr("fly"), x, y, 46*s, math.Sin(ti*40+fi)*0.3, window(ti, 0.2+fi*0.15, 0.4+fi*0.15)*fade, nil)
		}
	}
	return e
}

// ---------- 🤡 jack-in-the-box clown on a spring, honks twice ----------

func newClown(w, h int) effect {
	e := newScripted(w, h, 3.3)
	cx, size := e.w/2, 270*e.s
	start, top := e.h+size, e.h*0.5
	honks := []float64{1.15, 1.55}
	e.tick = func(e *scripted, dt float64) {
		if e.at("pop", 0.12) {
			e.burst(60, pPiece, cx, e.h, -math.Pi*0.85, -math.Pi*0.15, 900, 1600, 2, 2.8, 5, 8, confettiColors...)
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		y := lerp(start, top, spring(t, 14, 4.5))
		if t > 2.7 {
			k := window(t, 2.7, 3.2)
			y = lerp(top, start, k*k)
		}
		stretch := 0.25 * math.Exp(-4*t) * math.Sin(14*t)
		punch := 0.0
		for _, hk := range honks {
			punch += 0.28 * pulse(t, hk, 0.05)
			if d := t - hk; d > 0 && d < 0.5 {
				c.ring(cx, y, d*1000*s, 12*s, rgb{255, 70, 90}, (1-d/0.5)*0.8)
			}
		}
		// the spring coil under the clown
		prevX, prevY := cx, y+size*0.42
		for i := 1; i <= 16; i++ {
			yy := lerp(y+size*0.42, e.h+30*s, float64(i)/16)
			xx := cx + 38*s*float64(1-2*(i%2))
			c.line(prevX, prevY, xx, yy, 5*s, rgb{190, 195, 210}, 1, false)
			prevX, prevY = xx, yy
		}
		rot := 0.3*math.Exp(-2*t)*math.Sin(10*t) + 0.15*math.Sin(t*30)*(pulse(t, honks[0], 0.12)+pulse(t, honks[1], 0.12))
		sz := size * (1 + punch)
		c.imageXY(spr("clown"), cx, y, sz*(1-stretch*0.6), sz*(1+stretch), rot, 1, nil)
		e.fx.draw(c, s)
	}
	return e
}

// ---------- 🐔 chicken runs in, stops, looks around, sprints off ----------

func newChicken(w, h int) effect {
	e := newScripted(w, h, 3.0)
	size := 190 * e.s
	ground := e.h*0.84 - size/2
	feathers := []rgb{{255, 255, 255}, {245, 240, 235}}
	pos := func(t float64) (float64, bool) {
		switch {
		case t < 1.1:
			return lerp(e.w+150*e.s, e.w*0.5, t/1.1), true
		case t < 1.7:
			return e.w * 0.5, false
		default:
			k := window(t, 1.7, 2.5)
			return lerp(e.w*0.5, -250*e.s, k*k), true
		}
	}
	e.fx.gravity = 120 * e.s
	e.tick = func(e *scripted, dt float64) {
		x, running := pos(e.t)
		if running && rand.Float64() < dt*14 {
			e.burst(1, pShard, x+size*0.3, ground, -math.Pi*0.9, -math.Pi*0.5, 60, 200, 1.0, 1.6, 6, 10, feathers...)
			e.burst(1, pSmoke, x+size*0.25, ground+size*0.45, -math.Pi, 0, 30, 90, 0.5, 0.8, 12, 20, rgb{190, 170, 140})
		}
		if e.at("surprised", 1.2) {
			e.burst(14, pShard, x, ground-size*0.2, -math.Pi, 0, 200, 500, 0.9, 1.4, 6, 10, feathers...)
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		x, running := pos(t)
		y, rot := ground, 0.0
		img := spr("chicken")
		if running {
			y -= math.Abs(math.Sin(t*20)) * 45 * s
			rot = math.Sin(t*20) * 0.14
		} else {
			if t > 1.3 && t < 1.5 { // looks the other way
				img = spr("chicken_m")
			}
			y -= 70 * s * pulse(t, 1.2, 0.07) // startled hop
		}
		e.fx.draw(c, s)
		c.image(img, x, y, size, rot, 1, nil)
	}
	return e
}

// ---------- 👻 ghost swoops in and BOOs at you ----------

func newGhost(w, h int) effect {
	e := newScripted(w, h, 3.3)
	cx, cy := e.w/2, e.h*0.48
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		c.fill(rgb{10, 12, 30}, 0.35*window(t, 0, 0.4)*e.fade(0.7))
		x, y, size, a := cx, cy, 190*s, 0.9
		switch {
		case t < 1.3:
			k := easeOut(t / 1.3)
			x, y = lerp(e.w+220*s, cx, k), cy+math.Sin(t*6)*100*s
			a = 0.6 + 0.3*math.Sin(t*17)
		case t < 2.4:
			k := easeOutBack((t - 1.3) / 0.25)
			size = lerp(190*s, 560*s, k)
			shake := 14 * s * math.Exp(-(t-1.3)*3)
			x, y = cx+rnd(-1, 1)*shake, cy+rnd(-1, 1)*shake
			if d := t - 1.3; d < 0.5 {
				c.ring(cx, cy, d*1100*s, 16*s, rgb{200, 210, 255}, (1-d/0.5)*0.7)
			}
		default:
			k := window(t, 2.4, 3.1)
			x, y, size = lerp(cx, -200*s, k*k), lerp(cy, -150*s, k), lerp(560*s, 150*s, k)
			a = 1 - k
		}
		c.glow(x, y, size*0.7, rgb{170, 190, 255}, 0.25*a, true)
		c.image(spr("ghost"), x, y, size, math.Sin(t*4)*0.15, a, nil)
	}
	return e
}

// ---------- 🤯 pressure builds, head blows up ----------

func newMindblown(w, h int) effect {
	e := newScripted(w, h, 3.0)
	cx, cy := e.w/2, e.h*0.52
	const pop = 1.25
	e.tick = func(e *scripted, dt float64) {
		if e.at("boom", pop) {
			e.burst(80, pSpark, cx, cy-120*e.s, -math.Pi, 0, 400, 1300, 0.5, 1.1, 5, 10, gold, orange, white)
			e.burst(22, pSmoke, cx, cy-120*e.s, -math.Pi, 0, 150, 450, 1.0, 1.6, 30, 50, smoke)
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		size := 280 * s * easeOutBack(t/0.3)
		x, y := cx, cy
		if t < pop { // pressure: swelling, shaking harder, glowing red
			k := t / pop
			size *= 1 + 0.25*k
			x += rnd(-1, 1) * 12 * s * k
			y += rnd(-1, 1) * 12 * s * k
			c.glow(cx, cy, size*0.9, rgb{255, 60, 40}, 0.5*k, true)
		} else {
			y += 60 * s * math.Exp(-(t-pop)*6) * math.Sin((t-pop)*20)
			d := t - pop
			c.glow(cx, cy-120*s, 420*s, rgb{255, 240, 200}, math.Max(0, 1-d/0.3), true)
		}
		e.fx.draw(c, s)
		c.image(spr("mind"), x, y, size, 0, e.fade(0.5), nil)
		if t > pop {
			d := t - pop
			c.image(spr("boom"), cx, cy-170*s, 420*s*easeOutBack(d/0.25), math.Sin(d*30)*0.1*math.Exp(-d*4), 1-window(t, 2.1, 2.6), nil)
		}
	}
	return e
}

// ---------- 😴 dozing off, Zzz floats up, wakes with a jolt ----------

func newSleep(w, h int) effect {
	e := newScripted(w, h, 4.2)
	cx, cy, size := e.w/2, e.h*0.6, 270*e.s
	const wake = 3.1
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		for i := 0; i < 5; i++ {
			tt := t - 0.3 - float64(i)*0.5
			if tt < 0 || tt > 1.9 || t > wake {
				continue
			}
			x := cx + size*0.35 + tt*90*s + math.Sin(tt*3)*25*s
			y := cy - size*0.4 - tt*190*s
			c.image(spr("zzz"), x, y, 80*s*(0.6+tt*0.5), math.Sin(tt*2)*0.2, window(tt, 0, 0.2)*(1-window(tt, 1.4, 1.9)), nil)
		}
		size2 := size * easeOutBack(t/0.35)
		rot := 0.2 * math.Sin(t*1.7)
		y := cy + 10*s*math.Sin(t*1.7)
		if t > wake { // jolt awake
			d := t - wake
			y -= 80 * s * math.Exp(-d*5) * math.Abs(math.Cos(d*14))
			rot = 0.1 * math.Sin(d*40) * math.Exp(-d*4)
			c.ring(cx, cy, d*900*s, 10*s, gold, math.Max(0, 0.6-d))
		}
		c.image(spr("sleep"), cx, y, size2, rot, e.fade(0.5), nil)
	}
	return e
}

// ---------- 💸 it's raining money ----------

func newMoney(w, h int) effect {
	e := newScripted(w, h, 4.0)
	type bill struct{ t0, x0, v, amp, freq, flip, size float64 }
	bills := make([]bill, 40)
	for i := range bills {
		bills[i] = bill{rnd(0, 1.4), rnd(0, 1) * e.w, rnd(300, 540) * e.s, rnd(40, 120) * e.s, rnd(2, 4), rnd(4, 9), rnd(80, 125) * e.s}
	}
	e.paint = func(e *scripted, c *canvas) {
		for _, b := range bills {
			tt := e.t - b.t0
			if tt < 0 {
				continue
			}
			x := b.x0 + math.Sin(tt*b.freq)*b.amp
			y := -100*e.s + b.v*tt
			flutter := 0.25 + 0.75*math.Abs(math.Cos(tt*b.flip))
			c.imageXY(spr("money"), x, y, b.size*flutter, b.size, math.Sin(tt*b.freq)*0.45, e.fade(0.6), nil)
		}
	}
	return e
}

// ---------- 🙈 monkey peeks up, giggles, jumps out, drops away ----------

func newMonkey(w, h int) effect {
	e := newScripted(w, h, 3.1)
	cx, size := e.w/2, 320*e.s
	hidden, peek, up := e.h+size*0.7, e.h+size*0.18, e.h*0.55
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		x, y, rot, sx, sy := cx, hidden, 0.0, 1.0, 1.0
		switch {
		case t < 0.6:
			y = lerp(hidden, peek, easeOut(t/0.6))
		case t < 1.6: // giggling
			y = peek + math.Abs(math.Sin(t*16))*12*s
			x = cx + math.Sin((t-0.6)*12)*22*s
			rot = math.Sin(t*16) * 0.08
		case t < 2.5:
			k := easeOutBack((t - 1.6) / 0.35)
			y = lerp(peek, up, k)
			st := 0.2 * math.Exp(-(t-1.6)*5) * math.Sin((t-1.6)*20)
			sx, sy = 1-st, 1+st
			rot = math.Sin(t*22) * 0.1 * window(t, 1.9, 2.0)
		default:
			k := window(t, 2.5, 3.0)
			y = lerp(up, hidden, k*k)
		}
		c.imageXY(spr("monkey"), x, y, size*sx, size*sy, rot, 1, nil)
	}
	return e
}

// ---------- 🔥 a wall of fire flares up along the bottom ----------

func newFire(w, h int) effect {
	e := newScripted(w, h, 3.0)
	e.fx.gravity, e.fx.drag = -250*e.s, 0.8
	e.tick = func(e *scripted, dt float64) {
		k := window(e.t, 0, 0.3) * (1 - window(e.t, 1.9, 2.5))
		for i := 0; i < int(9*k+0.5); i++ {
			x := rnd(0, e.w)
			e.burst(1, pFire, x, e.h+10*e.s, -math.Pi*0.6, -math.Pi*0.4, 450, 1000*k, 0.35, 0.7, 24, 42, white)
		}
		if rand.Float64() < k*0.6 {
			e.burst(1, pSpark, rnd(0, e.w), e.h, -math.Pi*0.7, -math.Pi*0.3, 300, 700, 0.8, 1.4, 3, 6, orange, gold)
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		e.fx.draw(c, s)
		for i := 0; i < 5; i++ {
			fi := float64(i)
			k := easeOutBack((t - fi*0.08) / 0.35)
			size := 210 * s * k * (0.92 + 0.08*math.Sin(t*13+fi))
			x := (fi + 0.5) / 5 * e.w
			c.image(spr("fire"), x, e.h-size*0.4, size, math.Sin(t*9+fi)*0.06, e.fade(0.6), nil)
		}
	}
	return e
}

// ---------- 👏 big clapping hands with shock waves ----------

func newClap(w, h int) effect {
	e := newScripted(w, h, 2.7)
	cx, cy := e.w/2, e.h*0.5
	claps := []float64{0.35, 0.7, 1.05, 1.4, 1.75}
	e.fx.gravity = 900 * e.s
	e.tick = func(e *scripted, dt float64) {
		for i, tc := range claps {
			if e.at(string(rune('a'+i)), tc) {
				e.burst(16, pSpark, cx, cy, 0, 2*math.Pi, 300, 800, 0.3, 0.6, 4, 8, gold, white)
			}
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		squeeze := 0.0
		for _, tc := range claps {
			squeeze += pulse(t, tc, 0.045)
			if d := t - tc; d > 0 && d < 0.45 {
				c.ring(cx, cy, 120*s+d*1100*s, 12*s, gold, (1-d/0.45)*0.75)
			}
		}
		size := 300 * s * easeOutBack(t/0.3)
		e.fx.draw(c, s)
		c.imageXY(spr("clap"), cx, cy, size*(1-0.18*squeeze), size*(1+0.08*squeeze), 0, e.fade(0.5), nil)
	}
	return e
}

// ---------- 🎆 fireworks ----------

func newFireworks(w, h int) effect {
	e := newScripted(w, h, 4.0)
	e.fx.gravity, e.fx.drag = 220*e.s, 1.6
	type shell struct {
		t0, x0, x1, y1 float64
		col            rgb
	}
	palette := []rgb{{255, 80, 80}, {255, 210, 60}, {80, 200, 255}, {140, 255, 140}, {230, 120, 255}}
	shells := make([]shell, 5)
	for i := range shells {
		x0 := rnd(0.2, 0.8) * e.w
		shells[i] = shell{float64(i) * 0.4, x0, x0 + rnd(-120, 120)*e.s, rnd(0.15, 0.4) * e.h, palette[i%len(palette)]}
	}
	const flight = 0.8
	pos := func(sh shell, t float64) (float64, float64) {
		k := easeOut((t - sh.t0) / flight)
		return lerp(sh.x0, sh.x1, k), lerp(e.h, sh.y1, k)
	}
	e.tick = func(e *scripted, dt float64) {
		for i, sh := range shells {
			tt := e.t - sh.t0
			if tt > 0 && tt < flight {
				x, y := pos(sh, e.t)
				e.burst(2, pSpark, x, y, math.Pi*0.4, math.Pi*0.6, 20, 80, 0.2, 0.4, 3, 5, gold)
			}
			if e.at(string(rune('a'+i)), sh.t0+flight) {
				e.burst(110, pSpark, sh.x1, sh.y1, 0, 2*math.Pi, 150, 600, 1.0, 1.7, 7, 12, sh.col, sh.col, white)
			}
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s := e.s
		for _, sh := range shells {
			tt := e.t - sh.t0
			if tt > 0 && tt < flight {
				x, y := pos(sh, e.t)
				c.glow(x, y, 10*s, white, 1, true)
			}
			if d := tt - flight; d > 0 && d < 0.35 {
				c.glow(sh.x1, sh.y1, 160*s, sh.col, (1-d/0.35)*0.7, true)
			}
		}
		e.fx.draw(c, s)
	}
	return e
}

// ---------- 💯 stamp slams down ----------

func newHundred(w, h int) effect {
	e := newScripted(w, h, 2.7)
	cx, cy := e.w/2, e.h*0.5
	const hit = 0.22
	e.tick = func(e *scripted, dt float64) {
		if e.at("hit", hit) {
			e.burst(26, pSmoke, cx, cy+120*e.s, -math.Pi, 0, 250, 600, 0.6, 1.0, 20, 34, smoke)
			e.burst(24, pSpark, cx, cy, 0, 2*math.Pi, 300, 900, 0.3, 0.6, 4, 8, gold, rgb{255, 90, 90})
		}
	}
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		size, a, x := 340*s, 1.0, cx
		if t < hit {
			k := t / hit
			size *= lerp(3.5, 1, k*k)
			a = k
		} else {
			d := t - hit
			size *= 1 + 0.12*math.Exp(-8*d)*math.Sin(30*d)
			x += math.Sin(d*60) * math.Exp(-10*d) * 16 * s
			c.ring(cx, cy, 150*s+d*900*s, 14*s, rgb{255, 90, 90}, math.Max(0, 0.7-d*1.6))
		}
		e.fx.draw(c, s)
		c.image(spr("hundred"), x, cy, size, -0.18, a*e.fade(0.6), nil)
	}
	return e
}

// ---------- 😱 scream: anime speed lines, face zooms in shaking ----------

func newScream(w, h int) effect {
	e := newScripted(w, h, 2.5)
	cx, cy := e.w/2, e.h*0.5
	e.paint = func(e *scripted, c *canvas) {
		s, t := e.s, e.t
		f := e.fade(0.5)
		c.fill(rgb{20, 0, 10}, 0.3*window(t, 0, 0.15)*f)
		r0, r1 := 0.33*e.h, math.Hypot(e.w, e.h)*0.6
		for i := 0; i < 46; i++ {
			a := rnd(0, 2*math.Pi)
			c.line(cx+math.Cos(a)*r0*rnd(1, 1.3), cy+math.Sin(a)*r0*rnd(1, 1.3), cx+math.Cos(a)*r1, cy+math.Sin(a)*r1,
				2.2*s, white, 0.5*f, false)
		}
		size := lerp(60*s, 580*s, easeOutBack(t/0.35))
		if t > 1.9 {
			size *= 1 - 0.5*window(t, 1.9, 2.5)
		}
		shake := 16 * s
		c.image(spr("scream"), cx+rnd(-1, 1)*shake, cy+rnd(-1, 1)*shake, size, rnd(-0.06, 0.06), f, nil)
	}
	return e
}
