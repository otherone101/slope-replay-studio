package main

import (
	s "github.com/egoist/mygo/style"
	"math"
	"sort"
)

// Slope Plus 1.3.1 stores scene IDs, not individual road polygons.
// Define the running surfaces in local coordinates, with Z downhill.
const (
	dogleg    = 2
	jump      = 5
	splitJump = 6
	slope     = 19
	speedTile = 20
	bankLeft  = 22
	bankRight = 23
	thin      = 29
)

type strip struct {
	origin, across, down vec
	cols, rows           int
}

// The S-bend spans about 109.6 Z units. The run's two narrow road types
// use a centre anchor, unlike ordinary tiles which use a left corner.
func narrowPoint(kind int, z float64) vec {
	x := 0.
	lip := 52.32
	if kind == dogleg {
		t := min(1, z/106.65)
		x = 61 * t * (1 - t) * (t - .5)
		lip = 106.65
	}
	rise := max(0, z-lip)
	return vec{x - 2.5, -z + rise*.46 + .066*rise*rise, z}
}

// Visit strips from far to near, including the short upturned jump lips.
func road(o object, visit func(strip)) {
	at := o.pos
	emit := func(a, u, v vec, n, m int) { visit(strip{at.add(a), u, v, n, m}) }
	switch o.kind {
	case dogleg, thin:
		n := 5
		if o.kind == dogleg {
			n = 10
		}
		edge := func(i int) vec {
			switch i {
			case n + 2:
				return narrowPoint(o.kind, float64(n)*10.867+.96)
			case n + 1:
				return narrowPoint(o.kind, float64(n)*10.867-.72)
			case n:
				return narrowPoint(o.kind, float64(n)*10.867-2.02)
			}
			return narrowPoint(o.kind, float64(i)*10.867)
		}
		for i := n + 1; i >= 0; i-- {
			a := edge(i)
			rows := 5
			if i >= n {
				rows = 1
			}
			emit(a, vec{5, 0, 0}, edge(i+1).sub(a), 2, rows)
		}
	case bankLeft, bankRight:
		rise := 10.
		if o.kind == bankRight {
			rise = -10
		}
		emit(vec{0, -rise / 2, 0}, vec{16.75, rise, 0}, vec{0, -10, 10}, 5, 5)
	case jump, splitJump:
		lip := func(x, width float64, cols int, high bool) {
			points := [4]vec{{x, 0, 0}, {x, -7, 7}, {x, -7.68, 8.31}, {x, -8.02, 9.98}}
			if high {
				points = [4]vec{{x, 0, 0}, {x, -4.99, 4.98}, {x, -6.38, 7.61}, {x, -7.08, 11.06}}
			}
			for i := 2; i >= 0; i-- {
				rows := 1
				if i == 0 {
					rows = 3
				}
				emit(points[i], vec{width, 0, 0}, points[i+1].sub(points[i]), cols, rows)
			}
		}
		if o.kind == jump {
			lip(0, 10, 3, false)
		} else {
			lip(0, 10./3, 1, false)
			lip(20./3, 10./3, 1, false)
			lip(10./3, 10./3, 1, true)
		}
	case slope, speedTile:
		emit(vec{}, vec{10, 0, 0}, vec{0, -10, 10}, 3, 5)
	}
}

func (c camera) deck(o object) {
	road(o, func(part strip) {
		a, dx, dz := part.origin, part.across, part.down
		if a.z+dz.z < c.pos.z-12 {
			return
		}
		shade := uint8(255 * min(1, max(.08, 1.18-c.local(a).z/190)))
		col := s.RGB(0, shade, 0)
		if o.kind == speedTile {
			c.quad(a, a.add(dx), a.add(dx).add(dz), a.add(dz), black)
			for lane := 0; lane < 3; lane++ {
				for step := 0; step < 7; step++ {
					tip := a.add(dx.mul((float64(lane) + .5) / 3)).add(dz.mul((float64(step) + .8) / 7))
					back := dz.mul(-.04)
					for _, side := range []float64{-1, 1} {
						tail := tip.add(vec{side * 1.54, .59, -.59})
						c.quad(tip, tail, tail.add(back), tip.add(back), col)
					}
				}
			}
		} else {
			c.grid(a, dx, dz, part.cols, part.rows, col, .063)
		}
		if c.pos.z < a.z && a.z == o.pos.z {
			c.grid(a, dx, vec{0, -.65, 0}, part.cols, 1, col, .055)
		}
	})
}

func (c camera) world(run *replay, ms float64) {
	objs := run.objects

	i := run.index(ms)
	// Show the starting structure while the recording initializes, before
	// the first spawn event. Ball and camera remain on the original clock.
	visible := max(i, run.firstSpawn)
	t := 0.
	if i+1 < len(run.frames) {
		t = (ms - run.frames[i].ms) / (run.frames[i+1].ms - run.frames[i].ms)
	}
	c.city(run, i, t)
	end := sort.Search(len(objs), func(i int) bool { return objs[i].pos.z > c.pos.z+150 })
	// Cull by the longest section, not by a short radius around its origin.
	for end > 0 {
		z := objs[end-1].pos.z
		if z < c.pos.z-130 {
			break
		}
		start := end - 1
		for start > 0 && objs[start-1].pos.z == z {
			start--
		}
		for _, o := range objs[start:end] {
			if visible >= o.spawn && visible < o.stop {
				c.deck(o)
			}
		}
		for _, o := range objs[start:end] {
			if visible < o.spawn || visible >= o.stop {
				continue
			}
			a := o.position(i, t)
			switch o.kind {
			case 1:
				c.tower(a, 10)
			case 3:
				// Open shaft above the downhill tunnel, cut away at the camera.
				if c.pos.y > a.y+4 {
					for _, x := range []float64{1.66, 8.34} {
						c.grid(a.add(vec{x, 0, -5}), vec{0, 0, 6}, vec{0, 32, 0}, 3, 12, green, .045)
					}
				}
			case 9:
				c.hazard(a, 1.67, 1.46, 2.13)
			case 10:
				c.hazard(a, 1.67, 1.46, 2.13)
				c.hazard(a.add(vec{8.22, 0, 0}), 1.78, 1.46, 2.13)
			case 11, 12:
				c.hazard(a.add(vec{10. / 3, 0, 0}), 10./3, 2.13, 3.2)
			case 13, 14, 15:
				c.hazard(a, 10./3, 3.06, 2.13)
			case 32:
				c.tunnel(a, 30, false)
			case 33:
				c.tunnel(a, 40, true)
			case 35:
				c.tunnel(a, 60, true)
			}
		}
		end = start
	}
}

// Draw the lining from inside and the outer shell when approaching.
// The lower two panels on each side form the danger zone.
func (c camera) tunnel(a vec, length float64, round bool) {
	rel := c.pos.sub(a)
	along := (rel.z - rel.y) * .5
	if along > length+1 {
		return
	}
	side := rel.x - 5
	height := (rel.y + rel.z) / math.Sqrt2
	radius := math.Hypot(side, height)
	if along >= -2 && radius > 3.05 {
		return
	}
	depth := vec{0, -length, length}
	if !round {
		for _, x := range []float64{5. / 3, 25. / 3} {
			c.grid(a.add(vec{x, 0, 0}), depth, vec{0, 2.08, 2.08}, 15, 2, red, .05)
		}
		c.grid(a.add(vec{5. / 3, 2.08, 2.08}), vec{10. / 3, 0, 0}, depth, 2, 15, green, .05)
		return
	}
	point := func(i int, r float64) vec {
		sn, cs := math.Sincos(math.Pi * float64(i) / 9)
		return a.add(vec{5 + r*cs, r * sn / math.Sqrt2, r * sn / math.Sqrt2})
	}
	for i := 0; i < 9; i++ {
		col := green
		if i < 2 || i >= 7 {
			col = red
		}
		p, q := point(i, 3.34), point(i+1, 3.34)
		c.grid(p, q.sub(p), depth, 1, int(length/2), col, .05)
		if along < 0 {
			u, v := point(i, 5), point(i+1, 5)
			c.quad(p, q, v, u, black)
			c.line(p, u, 1.5, green)
			c.line(u, v, 2, green)
			c.line(p, q, 2, col)
		}
	}
}
