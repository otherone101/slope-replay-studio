package main

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type camera struct {
	p                       *ui.Painter
	pos, right, up, forward vec
	cx, cy, focal           float64
	viewport                ui.Rect
}

func lens(p *ui.Painter, r ui.Rect, f frame, mode int, run *replay) camera {
	pos, q, fov := f.cam, f.look, f.fov
	if mode != 1 {
		// Symmetric filter keeps camera motion identical after any seek.
		x := (run.sample(f.ms-80).ball.x + 2*f.ball.x + run.sample(f.ms+80).ball.x) / 4
		pos = vec{x, f.ball.y + 3.12, f.ball.z - 1.18}
		pitch := .90
		fov = (run.sample(f.ms-60).fov + 2*f.fov + run.sample(f.ms+60).fov) / 4
		if mode == 2 {
			pos = vec{x, f.ball.y + 14, f.ball.z - 2}
			pitch = 1.245
			fov = 76
		}
		q = quat{vec{math.Sin(pitch / 2), 0, 0}, math.Cos(pitch / 2)}
	}
	return camera{p, pos, q.rotate(vec{1, 0, 0}), q.rotate(vec{0, 1, 0}), q.rotate(vec{0, 0, 1}), float64(r.X + r.W/2), float64(r.Y + r.H/2), float64(r.H) / 2 / math.Tan(fov*math.Pi/360), r}
}

func (c camera) local(a vec) vec {
	d := a.sub(c.pos)
	return vec{d.dot(c.right), d.dot(c.up), d.dot(c.forward)}
}

func (c camera) screen(a vec) (float32, float32) {
	k := c.focal / a.z
	return float32(c.cx + k*a.x), float32(c.cy - k*a.y)
}

const near = .3

func cut(a, b vec) vec { return a.add(b.sub(a).mul((near - a.z) / (b.z - a.z))) }
func (c camera) line(a, b vec, w float32, col s.Color) {
	a, b = c.local(a), c.local(b)
	if a.z < near && b.z < near {
		return
	}
	if a.z < near {
		a = cut(a, b)
	} else if b.z < near {
		b = cut(b, a)
	}
	x, y := c.screen(a)
	u, v := c.screen(b)
	if max(x, u) < -w || min(x, u) > float32(c.cx*2)+w || max(y, v) < c.viewport.Y-w || min(y, v) > c.viewport.Y+c.viewport.H+w {
		return
	}
	c.p.StrokePolyline([][2]float32{{x, y}, {u, v}}, w, col)
}

func (c camera) quad(a, b, d, e vec, col s.Color) {
	// Reject faces outside any one of the five clipping planes.
	clip := 31
	for _, v := range [4]vec{a, b, d, e} {
		p := c.local(v)
		if p.z >= near {
			clip &^= 1
		}
		if p.x*c.focal >= -c.cx*p.z {
			clip &^= 2
		}
		if p.x*c.focal <= c.cx*p.z {
			clip &^= 4
		}
		if p.y*c.focal >= -float64(c.viewport.H)*.5*p.z {
			clip &^= 8
		}
		if p.y*c.focal <= float64(c.viewport.H)*.5*p.z {
			clip &^= 16
		}
		if clip == 0 {
			break
		}
	}
	if clip != 0 {
		return
	}
	var path ui.Path
	started := false
	put := func(v vec) {
		x, y := c.screen(v)
		if !started {
			path.MoveTo(x, y)
			started = true
		} else {
			path.LineTo(x, y)
		}
	}
	last := c.local(e)
	for _, v := range [4]vec{a, b, d, e} {
		next := c.local(v)
		if (next.z >= near) != (last.z >= near) {
			put(cut(last, next))
		}
		if next.z >= near {
			put(next)
		}
		last = next
	}
	if started {
		c.p.FillPath(path.Close(), col)
	}
}

func alpha(c s.Color, a float32) s.Color { c.A = uint8(255 * min(1, max(0, a))); return c }

var (
	black = s.RGB(0, 0, 0)
	green = s.RGB(0, 255, 0)
	red   = s.RGB(255, 0, 0)
)

// Project the stripes as part of the surface so they narrow with distance.
func (c camera) grid(a, u, v vec, cols, rows int, col s.Color, weight float64) {
	c.quad(a, a.add(u), a.add(u).add(v), a.add(v), black)
	stripes := func(across, along vec, n int) {
		half := across.mul(weight / float64(n) * .5)
		for i := 0; i <= n; i++ {
			start := a.add(across.mul(float64(i) / float64(n)))
			end := start.add(along)
			c.quad(start.sub(half), start.add(half), end.add(half), end.sub(half), col)
		}
	}
	stripes(u, v, cols)
	stripes(v, u, rows)
}

func (c camera) hazard(a vec, w, h, l float64) {
	dx, dy, dz := vec{w, 0, 0}, vec{0, h, h}, vec{0, -l, l}
	side := a
	if c.pos.x > a.x+w/2 {
		side = side.add(dx)
	}
	rows := max(1, int(math.Round(l/1.6)))
	c.grid(side, dz, dy, rows, 1, red, .055)
	if c.pos.z < a.z {
		c.grid(a, dx, dy, 1, 1, red, .06)
	}
	if c.pos.y+c.pos.z > a.y+a.z+2*h {
		c.grid(a.add(dy), dx, dz, 1, rows, red, .055)
	}
}

// Towers stand vertically in world space. Only draw grid lines on the
// faces toward the camera, with finer strokes near the vanishing point.
func (c camera) tower(top vec, size float64) {
	dx, dz, down := vec{size, 0, 0}, vec{0, 0, size}, vec{0, -size * 5, 0}
	c.wireTower(top, dx, dz, down, 1)
}

func (c camera) wireTower(top, dx, dz, down vec, scale float64) {
	face := func(p, u, v vec, rows int) {
		q, b, d := p.add(u), p.add(v), p.add(u).add(v)
		c.quad(p, q, d, b, black)
		stripe := func(a, b vec) {
			z := max(1, c.local(a).z)
			intensity := min(1, max(.04, 1.08-z/(240*scale)))
			w := float32(max(.62, min(4, c.focal*.082*scale/z)))
			c.line(a, b, w, s.RGB(0, uint8(255*intensity), 0))
		}
		for i := 0; i <= 4; i++ {
			off := u.mul(float64(i) / 4)
			start := p.add(off)
			for k := 0; k < rows; k += 5 {
				end := p.add(off).add(v.mul(float64(min(k+5, rows)) / float64(rows)))
				stripe(start, end)
				start = end
			}
		}
		for i := 0; i <= rows; i++ {
			off := v.mul(float64(i) / float64(rows))
			stripe(p.add(off), q.add(off))
		}
	}
	side := top
	if c.pos.x > top.x+dx.x/2 {
		side = side.add(dx)
	}
	face(side, dz, down, 20)
	if top.sub(c.pos).dot(dz) > 0 {
		face(top, dx, down, 20)
	}
	if top.sub(c.pos).dot(down) > 0 {
		face(top, dx, dz, 4)
	}
}

// Build the background in the downhill coordinate system. The recorded
// building group moves laterally independently of any individual platform.
func (c camera) city(run *replay, index int, t float64) {
	if len(run.backgroundX) == 0 {
		return
	}
	const size = 60.
	const spacing = 2 * size
	x := float64(run.backgroundX[index])
	if index+1 < len(run.frames) {
		x += (float64(run.backgroundX[index+1]) - x) * t
	}
	forward := vec{0, -(1 / math.Sqrt2), (1 / math.Sqrt2)}
	up := vec{0, (1 / math.Sqrt2), (1 / math.Sqrt2)}
	along := c.pos.dot(forward)
	row := int(math.Floor(along / spacing))
	for n := row + 9; n >= row; n-- {
		z := float64(n)*spacing + 8
		ground := run.elevation(z)
		for lane := 4; lane >= 1; lane-- {
			seed := uint32(n)*2654435761 + uint32(lane)*2246822519
			seed ^= seed >> 16
			seed *= 0x7feb352d
			seed ^= seed >> 15
			height := float64(seed%155) - 105 + float64(lane)*23
			// Descend with the track over long runs, keeping each tower fixed
			// while it passes through view.
			height += ground
			for _, sign := range []float64{-1, 1} {
				center := x + sign*(float64(lane)+.5)*size
				top := vec{center - size/2, 0, 0}.add(forward.mul(z)).add(up.mul(height))
				c.wireTower(top, vec{size, 0, 0}, forward.mul(size), up.mul(-5*size), 6)
			}
		}
	}
}

func (c camera) sphere(f frame) {
	center := c.local(f.ball)
	if center.z < near {
		return
	}
	// Perspective shifts the apparent centre of an off-axis sphere.
	denom := center.z*center.z - .25
	if denom <= 0 {
		return
	}
	x, y := c.screen(vec{center.x, center.y, denom / center.z})
	r := float32(c.focal * .5 / math.Sqrt(denom) * math.Sqrt(1+(center.x*center.x+center.y*center.y)/denom))
	box := rect(x-r, y-r, r*2, r*2)
	c.p.Fill(box, black, r)
	c.p.Border(box, s.RGB(0, 130, 0), .9, r)
	// Rotate meridians and parallels using the saved quaternion. Compress
	// stroke width at grazing angles as the stripes turn away.
	ring := func(point func(float64) vec) {
		var prev vec
		for i := 0; i <= 64; i++ {
			n := f.spin.rotate(point(math.Pi * float64(i) / 32))
			front := n.dot(c.pos.sub(f.ball)) - .5
			if i > 0 && front >= 0 && prev.dot(c.pos.sub(f.ball)) >= .5 {
				w := r * .089 * float32(math.Sqrt(front/center.z))
				c.line(f.ball.add(prev.mul(.5)), f.ball.add(n.mul(.5)), max(.75, w), green)
			}
			prev = n
		}
	}
	for i := 0; i < 4; i++ {
		sn, cs := math.Sincos(float64(i) * math.Pi / 4)
		ring(func(t float64) vec { a, b := math.Sincos(t); return vec{a * cs, b, a * sn} })
	}
	for i := -2; i <= 2; i++ {
		h, w := math.Sincos(float64(i) * math.Pi / 5)
		ring(func(t float64) vec { a, b := math.Sincos(t); return vec{a * w, h, b * w} })
	}
}

func scene(p *ui.Painter, r ui.Rect, run *replay, f frame, mode int) {
	p.Clip(r, 0, func() {
		p.Fill(r, black, 0)
		c := lens(p, r, f, mode, run)
		c.world(run, f.ms)
		c.sphere(f)
	})
}
