package main

import (
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// meshView draws the game's own meshes and textures with a software
// rasterizer that follows what Unity's Unlit/Texture shader does on
// WebGL: the texel colour, unlit, with bilinear filtering inside the
// nearest stored mip level (Unity's Bilinear mode), depth testing and the
// camera's 0.3–2000 clip range.
type meshView struct {
	models [ballMesh + 1]*mesh
	font   []byte

	pixels *image.RGBA
	depth  []float32
	bitmap *ui.Bitmap
	local  []vertex
	tris   []triangle
	items  []drawItem
	strips [][]int32

	// What the GPU renderer draws with: the texture atlas, the
	// triangles' order nearest first, and each frame's uploads.
	atlas     *ui.Bitmap
	drawOrder []int32
	gpu       gpuFrame

	// quality scales the render resolution while playing so each frame
	// keeps to its budget on slow machines; paused frames draw in full.
	quality float64
	cost    float64 // smoothed milliseconds per raster
}

type drawItem struct {
	id       int
	pos      vec
	rotation quat
	dist     float64
}

// triangle holds a projected triangle's plane equations: 1/z, u/z and v/z
// (u and v in texels) are linear in screen space.
type triangle struct {
	x0, y0                 float64 // the first vertex, which the planes start from
	bx, by, cx, cy         float64 // barycentric gradients of the second and third vertices
	z0, zx, zy             float64
	u0, ux, uy, v0, vx, vy float64
	left, right            int
	top, bottom            int
	m                      *mesh
	id                     int
	near                   float64 // the largest 1/z of its vertices, which the GPU orders by
}

const (
	stripRows = 16
	farClip   = 2000.
	frameGoal = 12. // milliseconds of rasterizing a frame may take while playing
)

func (m *meshView) draw(p *ui.Painter, r ui.Rect, run *replay, f frame, mode int, adapt bool) {
	if m.quality == 0 {
		m.quality = 1
	}
	if !adapt {
		m.quality = 1
	}
	scale := float64(max(1, p.Scale()))
	// Cap the work at about four million pixels whatever the display.
	if px := float64(r.W) * float64(r.H) * scale * scale; px > 4e6 {
		scale *= math.Sqrt(4e6 / px)
	}
	scale *= m.quality
	w, h := max(1, int(float64(r.W)*scale+.5)), max(1, int(float64(r.H)*scale+.5))
	if m.pixels == nil || m.pixels.Rect.Dx() != w || m.pixels.Rect.Dy() != h {
		m.pixels = image.NewRGBA(image.Rect(0, 0, w, h))
		m.depth = make([]float32, w*h)
	}
	start := time.Now()
	m.render(run, f, mode, w, h)
	if adapt {
		ms := float64(time.Since(start).Microseconds()) / 1000
		m.cost += (ms - m.cost) * .25
		switch {
		case m.cost > frameGoal && m.quality > .45:
			m.quality = max(.45, m.quality*.9)
		case m.cost < frameGoal*.6 && m.quality < 1:
			m.quality = min(1, m.quality*1.05)
		}
	}
	if m.bitmap == nil {
		m.bitmap = ui.NewBitmap(m.pixels)
	} else {
		m.bitmap.Update(m.pixels)
	}
	p.Image(m.bitmap, r, ui.FillBox)
}

// render draws the scene at f into the w×h pixel buffer.
func (m *meshView) render(run *replay, f frame, mode int, w, h int) {
	m.build(run, f, mode, w, h)
	m.raster(w, h)
}

// build projects the visible triangles of the scene at f for a w×h pixel
// view, nearest objects first.
func (m *meshView) build(run *replay, f frame, mode int, w, h int) {
	c := lens(nil, rect(0, 0, float32(w), float32(h)), f, mode, run)
	m.tris = m.tris[:0]
	m.items = m.items[:0]
	i := run.index(f.ms)
	visible := max(i, run.firstSpawn)
	t := 0.
	if i+1 < len(run.frames) {
		t = (f.ms - run.frames[i].ms) / (run.frames[i+1].ms - run.frames[i].ms)
	}
	add := func(id int, pos vec, rotation quat) {
		model := m.models[id]
		if model == nil {
			return
		}
		center := c.local(pos.add(model.center))
		if !c.sees(center, model.radius) {
			return
		}
		m.items = append(m.items, drawItem{id, pos, rotation, center.z})
	}
	add(ballMesh, f.ball, f.spin)
	first := sort.Search(len(run.objects), func(j int) bool { return run.objects[j].pos.z >= c.pos.z-140 })
	for _, o := range run.objects[first:] {
		if o.pos.z > c.pos.z+farClip {
			break
		}
		if o.kind == 0 || o.spawn > visible || o.stop <= visible {
			continue
		}
		add(o.kind, o.position(i, t), quat{})
	}
	for _, o := range run.buildings {
		if o.spawn > visible || o.stop <= visible {
			continue
		}
		add(0, o.position(i, t), quat{})
	}
	// Near objects first, so the depth test rejects most hidden pixels
	// before they are textured.
	sort.Slice(m.items, func(a, b int) bool { return m.items[a].dist < m.items[b].dist })
	for _, it := range m.items {
		m.place(c, it.id, it.pos, it.rotation, w, h)
	}
}

// raster fills the pixel buffer from the built triangles, in strips of
// rows spread over every core.
func (m *meshView) raster(w, h int) {

	strips := (h + stripRows - 1) / stripRows
	if cap(m.strips) < strips {
		m.strips = make([][]int32, strips)
	}
	m.strips = m.strips[:strips]
	for k := range m.strips {
		m.strips[k] = m.strips[k][:0]
	}
	for n, tr := range m.tris {
		for k := tr.top / stripRows; k <= (tr.bottom-1)/stripRows; k++ {
			m.strips[k] = append(m.strips[k], int32(n))
		}
	}
	var next atomic.Int32
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for {
				k := int(next.Add(1)) - 1
				if k >= strips {
					return
				}
				m.strip(k*stripRows, min(h, (k+1)*stripRows), w, m.strips[k])
			}
		})
	}
	wg.Wait()
}

// sees reports whether a sphere in camera space may show in the frustum.
func (c camera) sees(p vec, r float64) bool {
	if p.z+r < near || p.z-r > farClip {
		return false
	}
	side := math.Hypot(c.focal, c.cx)
	if c.focal*p.x-c.cx*p.z > r*side || -c.focal*p.x-c.cx*p.z > r*side {
		return false
	}
	vert := math.Hypot(c.focal, c.cy)
	return c.focal*p.y-c.cy*p.z <= r*vert && -c.focal*p.y-c.cy*p.z <= r*vert
}

func (m *meshView) place(c camera, id int, pos vec, rotation quat, w, h int) {
	model := m.models[id]
	if len(m.local) < len(model.vertices) {
		m.local = make([]vertex, len(model.vertices))
	}
	for i, v := range model.vertices {
		if id == ballMesh {
			v.point = rotation.rotate(v.point)
		}
		v.point = c.local(pos.add(v.point))
		m.local[i] = v
	}
	for _, f := range model.faces {
		a, b, d := m.local[f[0]], m.local[f[1]], m.local[f[2]]
		if min(a.point.z, b.point.z, d.point.z) >= near {
			m.project(c, id, a, b, d, w, h)
		} else if max(a.point.z, b.point.z, d.point.z) > near {
			// Clip in camera space, preserving UVs on both sides of a cut.
			var clipped [4]vertex
			n := 0
			last := d
			for _, next := range [3]vertex{a, b, d} {
				if (last.point.z >= near) != (next.point.z >= near) {
					t := (near - last.point.z) / (next.point.z - last.point.z)
					clipped[n] = vertex{cut(last.point, next.point), last.u + t*(next.u-last.u), last.v + t*(next.v-last.v)}
					n++
				}
				if next.point.z >= near {
					clipped[n] = next
					n++
				}
				last = next
			}
			for j := 2; j < n; j++ {
				m.project(c, id, clipped[0], clipped[j-1], clipped[j], w, h)
			}
		}
	}
}

func (m *meshView) project(c camera, id int, v0, v1, v2 vertex, w, h int) {
	type point struct{ x, y, z, u, v float64 }
	at := func(v vertex) point {
		z := 1 / v.point.z
		return point{c.cx + c.focal*v.point.x*z, c.cy - c.focal*v.point.y*z, z, 32 * v.u * z, 32 * v.v * z}
	}
	a, b, d := at(v0), at(v1), at(v2)
	area := (b.x-a.x)*(d.y-a.y) - (b.y-a.y)*(d.x-a.x)
	if area <= 1e-6 {
		return // back facing or degenerate
	}
	l := max(0, int(math.Ceil(min(a.x, b.x, d.x)-.5)))
	r := min(w, int(math.Floor(max(a.x, b.x, d.x)-.5))+1)
	top := max(0, int(math.Ceil(min(a.y, b.y, d.y)-.5)))
	bottom := min(h, int(math.Floor(max(a.y, b.y, d.y)-.5))+1)
	if r <= l || bottom <= top {
		return
	}
	tr := triangle{x0: a.x, y0: a.y, left: l, right: r, top: top, bottom: bottom, m: m.models[id], id: id,
		near: max(a.z, b.z, d.z)}
	tr.bx, tr.by = (d.y-a.y)/area, (a.x-d.x)/area
	tr.cx, tr.cy = (a.y-b.y)/area, (b.x-a.x)/area
	plane := func(fa, fb, fd float64) (float64, float64, float64) {
		return fa, (fb-fa)*tr.bx + (fd-fa)*tr.cx, (fb-fa)*tr.by + (fd-fa)*tr.cy
	}
	tr.z0, tr.zx, tr.zy = plane(a.z, b.z, d.z)
	tr.u0, tr.ux, tr.uy = plane(a.u, b.u, d.u)
	tr.v0, tr.vx, tr.vy = plane(a.v, b.v, d.v)
	m.tris = append(m.tris, tr)
}

// span returns the pixels [lo, hi) of row y whose centres lie inside tr.
func (tr *triangle) span(y float64) (int, int) {
	dy := y - tr.y0
	lo, hi := float64(tr.left)+.5, float64(tr.right)-.5
	// Each barycentric weight w(x) = w0 + k(x - x0) must stay >= 0.
	limit := func(w0, k float64) {
		const eps = 1e-9
		switch {
		case k > 0:
			lo = max(lo, tr.x0-(w0+eps)/k)
		case k < 0:
			hi = min(hi, tr.x0-(w0+eps)/k)
		case w0 < -eps:
			hi = lo - 1
		}
	}
	wb, wc := tr.by*dy, tr.cy*dy
	limit(wb, tr.bx)
	limit(wc, tr.cx)
	limit(1-wb-wc, -tr.bx-tr.cx)
	if hi < lo {
		return 0, 0
	}
	return int(math.Ceil(lo - .5)), int(math.Floor(hi-.5)) + 1
}

// mipLevel picks the stored level GL_LINEAR_MIPMAP_NEAREST samples for a
// texel footprint whose larger axis spans sqrt(rho2) texels per pixel.
func mipLevel(rho2 float64) int {
	switch {
	case rho2 <= 2: // lambda <= 0.5
		return 0
	case rho2 <= 8:
		return 1
	case rho2 <= 32:
		return 2
	case rho2 <= 128:
		return 3
	case rho2 <= 512:
		return 4
	}
	return 5
}

// sample filters the repeating texture bilinearly within one level; u and
// v are in level-0 texels.
func (m *mesh) sample(u, v float64, level int) byte {
	pixels := m.levels[level]
	side := 32 >> level
	mask := side - 1
	shift := float64(int(1) << (8 - level))
	// The offset, a multiple of every period, keeps the conversion's
	// truncation a floor for any coordinate the scene uses.
	x, y := int((u+1<<20)*shift)-128, int((v+1<<20)*shift)-128
	i, j := x>>8&mask, (y>>8&mask)*side
	k, l := (i+1)&mask, (j+side)&(side*side-1)
	x &= 255
	y &= 255
	a := int(pixels[j+i])*(256-x) + int(pixels[j+k])*x
	b := int(pixels[l+i])*(256-x) + int(pixels[l+k])*x
	return byte((a*(256-y) + b*y) >> 16)
}

func (m *meshView) strip(start, end, width int, tris []int32) {
	pixels := m.pixels.Pix
	clear(m.depth[start*width : end*width])
	for j := start * width * 4; j < end*width*4; j += 4 {
		pixels[j], pixels[j+1], pixels[j+2], pixels[j+3] = 0, 0, 0, 255
	}
	for _, n := range tris {
		tr := &m.tris[n]
		lo, hi := max(start, tr.top), min(end, tr.bottom)
		for y := lo; y < hi; y++ {
			yc := float64(y) + .5
			x0, x1 := tr.span(yc)
			if x0 >= x1 {
				continue
			}
			dx, dy := float64(x0)+.5-tr.x0, yc-tr.y0
			z := tr.z0 + tr.zx*dx + tr.zy*dy
			uz := tr.u0 + tr.ux*dx + tr.uy*dy
			vz := tr.v0 + tr.vx*dx + tr.vy*dy
			row := y * width
			for x := x0; x < x1; x++ {
				j := row + x
				if z >= 1/farClip && float32(z) > m.depth[j] {
					m.depth[j] = float32(z)
					u, v := uz/z, vz/z
					// Screen derivatives of u and v under perspective.
					ax, bx := tr.ux-u*tr.zx, tr.vx-v*tr.zx
					ay, by := tr.uy-u*tr.zy, tr.vy-v*tr.zy
					rho2 := max(ax*ax+bx*bx, ay*ay+by*by) / (z * z)
					o := j * 4
					pixels[o], pixels[o+1] = 0, 0
					pixels[o+tr.m.channel] = tr.m.sample(u, v, mipLevel(rho2))
				}
				z += tr.zx
				uz += tr.ux
				vz += tr.vx
			}
		}
	}
}
