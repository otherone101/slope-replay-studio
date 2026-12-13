package main

import (
	"cmp"
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// The GPU renderer draws the triangles the software rasterizer would,
// with the same plane equations, coverage rule, nearest-wins depth test,
// mip selection and bilinear filtering, in a fragment shader. The CPU
// sorts the triangles nearest first and lists, for each 16×16 tile of
// the view, those that may cover it; each tile is then one instance of
// one instanced draw, whose shader finds the nearest triangle under each
// pixel from the lists and textures it. MyGo compiles the shader for
// whichever GPU API draws (Direct3D 11 on Windows, OpenGL on Linux,
// Metal on macOS, and Vulkan when exporting), so it runs on AMD, NVIDIA
// and Intel GPUs alike.

const (
	tileSize   = 32
	dataWidth  = 1024 // texels a row of the data texture holds
	recordSize = 18   // floats of a triangle's record: 17 and its texture
)

// triangleShader reads, from image1, the triangles' records, 17 float32
// texels each (their bits in a texel's bytes): an origin inside the
// triangle's visible bounds, then from it the two barycentric weights'
// planes, the 1/z plane, and the u/z and v/z planes, each plane a value
// at the origin and its gradients, small numbers float32 keeps precise;
// and, after them, the tiles' lists, a texel an entry: a triangle's
// index in the red and green bytes, and in blue and alpha the largest 1/z
// it reaches in the tile, a bfloat16 rounded up, which orders the list.
// Each
// instance is a tile: where its list starts, how long it is, and its
// corner in pixels.
var triangleShader = shader.MustCompile(triangleSource)

const triangleSource = `package main

func fetch(i float) vec4 {
	return image1At(vec2(mod(i, 1024)+0.5, floor(i/1024)+0.5))
}

// decode rebuilds a float32 from the bytes of its bits.
func decode(t vec4) float {
	b := floor(t*255 + 0.5)
	e := mod(b.a, 128)*2 + floor(b.b/128)
	if e == 0 {
		return 0
	}
	v := (1 + (mod(b.b, 128)*65536+b.g*256+b.r)/8388608) * exp2(e-127)
	if b.a >= 128 {
		return -v
	}
	return v
}

// key rebuilds a positive bfloat16 from its two bytes.
func key(lo float, hi float) float {
	return (1 + mod(lo, 128)/128) * exp2(mod(hi, 128)*2+floor(lo/128)-127)
}

func value(record float, i float) float {
	return decode(fetch(record + i))
}

func level(rho2 float) float {
	if rho2 <= 2 {
		return 0
	}
	if rho2 <= 8 {
		return 1
	}
	if rho2 <= 32 {
		return 2
	}
	if rho2 <= 128 {
		return 3
	}
	if rho2 <= 512 {
		return 4
	}
	return 5
}

// wrap repeats a texel index over side texels, floored for negative
// ones as on every backend (mod's sign differs between them).
func wrap(i float, side float) float {
	return i - side*floor(i/side)
}

func texel(origin vec2, side float, i float, j float) float {
	return image0At(origin + vec2(wrap(i, side)+0.5, wrap(j, side)+0.5)).g
}

func Fragment(dst vec4, pos vec2) vec4 {
	pix := vec2(instanceData(2), instanceData(3)) + pos*pixelScale()
	start := instanceData(0)
	count := int(instanceData(1))
	best := 1.0 / 2000
	found := -1.0
	zx := 0.0
	zy := 0.0
	for i := 0; i < 65536; i++ {
		if i >= count {
			break
		}
		entry := floor(fetch(start+float(i))*255 + 0.5)
		if key(entry.b, entry.a) <= best {
			break // the rest lie farther than what this pixel shows
		}
		record := (entry.r + entry.g*256) * 18
		d := pix - vec2(value(record, 0), value(record, 1))
		wb := value(record, 2) + value(record, 3)*d.x + value(record, 4)*d.y
		wc := value(record, 5) + value(record, 6)*d.x + value(record, 7)*d.y
		if wb >= -1e-5 && wc >= -1e-5 && wb+wc <= 1+1e-5 {
			gx := value(record, 9)
			gy := value(record, 10)
			z := value(record, 8) + gx*d.x + gy*d.y
			if z > best {
				best = z
				found = record
				zx = gx
				zy = gy
			}
		}
	}
	if found < 0 {
		discard()
		return vec4(0)
	}
	d := pix - vec2(value(found, 0), value(found, 1))
	z := best
	texture := value(found, 17)
	ux := value(found, 12)
	uy := value(found, 13)
	vx := value(found, 15)
	vy := value(found, 16)
	u := (value(found, 11) + ux*d.x + uy*d.y) / z
	v := (value(found, 14) + vx*d.x + vy*d.y) / z
	ax := ux - u*zx
	bx := vx - v*zx
	ay := uy - u*zy
	by := vy - v*zy
	l := level(max(ax*ax+bx*bx, ay*ay+by*by) / (z * z))
	side := 32 / exp2(l)
	model := floor(texture/2 + 0.25)
	origin := vec2(64-2*side, model*32)
	if l == 0 {
		origin.x = 0
	}
	tu := u/exp2(l) - 0.5
	tv := v/exp2(l) - 0.5
	ti := floor(tu)
	tj := floor(tv)
	fx := tu - ti
	fy := tv - tj
	top := mix(texel(origin, side, ti, tj), texel(origin, side, ti+1, tj), fx)
	bottom := mix(texel(origin, side, ti, tj+1), texel(origin, side, ti+1, tj+1), fx)
	c := mix(top, bottom, fy)
	if texture-2*model > 0.5 {
		return vec4(0, c, 0, 1)
	}
	return vec4(c, 0, 0, 1)
}
`

// atlasLevel returns where a model's mip level lies in the atlas: each
// model has a 64×32 cell, level 0 at its left and level n > 0 at x = 64 −
// 2·side, so levels 1–5 sit at 32, 48, 56, 60 and 62.
func atlasLevel(id, level int) (x, y int) {
	if level == 0 {
		return 0, id * 32
	}
	return 64 - 2*(32>>level), id * 32
}

// textureAtlas packs every model's stored levels into one bitmap, each
// texel's value in all three colour channels.
func (m *meshView) textureAtlas() *ui.Bitmap {
	if m.atlas != nil {
		return m.atlas
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 32*len(m.models)))
	for id, model := range m.models {
		if model == nil {
			continue
		}
		for level, pixels := range model.levels {
			side := 32 >> level
			ox, oy := atlasLevel(id, level)
			for j := range side {
				for i := range side {
					o := img.PixOffset(ox+i, oy+j)
					v := pixels[j*side+i]
					img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = v, v, v, 255
				}
			}
		}
	}
	m.atlas = ui.NewBitmap(img)
	return m.atlas
}

// tileEntry is a triangle a tile lists, and the largest 1/z it reaches
// there.
type tileEntry struct {
	slot int32
	key  uint16 // a bfloat16, which orders as its bits do
}

// keyUp returns v as a bfloat16, the high half of its float32 bits,
// rounded up: a bound rounded up stays a bound, and positive values order
// as their bits do.
func keyUp(v float64) uint16 {
	if v <= 0 {
		return 0
	}
	bits := math.Float32bits(float32(v * (1 + 1e-7)))
	if bits&0xffff != 0 {
		bits += 0x10000
	}
	return uint16(bits >> 16)
}

// gpuFrame is what one frame of the GPU renderer uploads and draws.
type gpuFrame struct {
	tiles  [][]tileEntry // each tile's triangles, nearest first
	starts []int         // where each tile's list starts in the texels
	images [2]*image.RGBA
	flip   int
	data   *ui.Bitmap
	rects  []ui.Rect // the tiles with triangles, in pixels
	inst   []float32
	quads  []ui.Rect // rects in DIPs, as drawn

	// What the last frame drew, which a repaint of the same frame (a
	// hover, the controls fading) draws again without preparing it.
	run        *replay
	ms         float64
	mode, w, h int
}

// drawGPU draws the scene at f into r on the GPU at the window's full
// resolution.
func (m *meshView) drawGPU(p *ui.Painter, r ui.Rect, run *replay, f frame, mode int) {
	scale := max(1, p.Scale())
	w, h := max(1, int(r.W*scale+.5)), max(1, int(r.H*scale+.5))
	p.Fill(r, ink, 0)
	g := &m.gpu
	if g.data == nil || g.run != run || g.ms != f.ms || g.mode != mode || g.w != w || g.h != h {
		m.prepareGPU(run, f, mode, w, h)
		g.run, g.ms, g.mode, g.w, g.h = run, f.ms, mode, w, h
	}
	if len(g.rects) == 0 {
		return
	}
	g.quads = g.quads[:0]
	for _, q := range g.rects {
		g.quads = append(g.quads, ui.Rect{X: r.X + q.X/scale, Y: r.Y + q.Y/scale, W: q.W / scale, H: q.H / scale})
	}
	atlas := m.textureAtlas()
	p.Clip(r, 0, func() {
		for at := 0; at < len(g.quads); at += shader.MaxInstances {
			end := min(len(g.quads), at+shader.MaxInstances)
			triangleShader.DrawInstances(p, shader.Instances{Rects: g.quads[at:end], Data: g.inst[at*4 : end*4], Stride: 4},
				shader.Options{Images: [4]*ui.Bitmap{atlas, g.data}})
		}
	})
}

// prepareGPU builds the scene's triangles for a w×h pixel view, lists
// each tile's, and uploads the records and lists, spreading the work
// over every core.
func (m *meshView) prepareGPU(run *replay, f frame, mode int, w, h int) {
	g := &m.gpu
	m.build(run, f, mode, w, h)
	m.order()
	cols, rows := (w+tileSize-1)/tileSize, (h+tileSize-1)/tileSize
	if cap(g.tiles) < cols*rows {
		g.tiles = make([][]tileEntry, cols*rows)
		g.starts = make([]int, cols*rows)
	}
	g.tiles, g.starts = g.tiles[:cols*rows], g.starts[:cols*rows]

	// Each worker lists the triangles of whole rows of tiles, in the
	// triangles' order, so no two write the same list.
	parallel(rows, func(ty int) {
		row := g.tiles[ty*cols : (ty+1)*cols]
		for k := range row {
			row[k] = row[k][:0]
		}
		top, bottom := ty*tileSize, min(h, (ty+1)*tileSize)
		for slot, n := range m.drawOrder {
			tr := &m.tris[n]
			if tr.bottom <= top || tr.top >= bottom {
				continue
			}
			y0i, y1i := max(tr.top, top), min(tr.bottom, bottom)
			lo, hi := tr.band(y0i, y1i)
			lo, hi = max(tr.left, lo-1), min(tr.right, hi+1)
			y0, y1 := float64(y0i)+.5, float64(y1i)-.5
			for tx := lo / tileSize; tx <= (hi-1)/tileSize && hi > lo; tx++ {
				// 1/z is linear across the screen: its largest value over
				// the tile's part of the bounds is at one of its corners.
				x0, x1 := float64(max(lo, tx*tileSize))+.5, float64(min(hi, (tx+1)*tileSize))-.5
				dx0, dx1, dy0, dy1 := x0-tr.x0, x1-tr.x0, y0-tr.y0, y1-tr.y0
				key := tr.z0 + max(tr.zx*dx0, tr.zx*dx1) + max(tr.zy*dy0, tr.zy*dy1)
				row[tx] = append(row[tx], tileEntry{int32(slot), keyUp(min(tr.near, key))})
			}
		}
		// Insertion sort: the lists are short and mostly in order.
		for _, list := range row {
			for i := 1; i < len(list); i++ {
				for j := i; j > 0 && list[j].key > list[j-1].key; j-- {
					list[j], list[j-1] = list[j-1], list[j]
				}
			}
		}
	})

	// The records come first, then the lists, each where the counts put it.
	g.rects, g.inst = g.rects[:0], g.inst[:0]
	at := len(m.drawOrder) * recordSize
	for k, list := range g.tiles {
		g.starts[k] = at
		if len(list) == 0 {
			continue
		}
		tx, ty := k%cols*tileSize, k/cols*tileSize
		g.rects = append(g.rects, ui.Rect{X: float32(tx), Y: float32(ty), W: float32(min(tileSize, w-tx)), H: float32(min(tileSize, h-ty))})
		g.inst = append(g.inst, float32(at), float32(len(list)), float32(tx), float32(ty))
		at += len(list)
	}

	// Upload the texels; the bitmap keeps the image it was last given, so
	// each frame fills the other one of two.
	height := 1 << max(4, bitsFor((at+dataWidth-1)/dataWidth))
	g.flip ^= 1
	img := g.images[g.flip]
	if img == nil || img.Rect.Dy() != height {
		img = image.NewRGBA(image.Rect(0, 0, dataWidth, height))
		g.images[g.flip] = img
	}
	pix := img.Pix
	parallel((len(m.drawOrder)+63)/64, func(chunk int) {
		for slot := chunk * 64; slot < min(len(m.drawOrder), (chunk+1)*64); slot++ {
			tr := &m.tris[m.drawOrder[slot]]
			ox, oy := float64(tr.left+tr.right)/2, float64(tr.top+tr.bottom)/2
			dx, dy := ox-tr.x0, oy-tr.y0
			o := 4 * slot * recordSize
			for i, v := range [recordSize]float64{ox, oy, tr.bx*dx + tr.by*dy, tr.bx, tr.by, tr.cx*dx + tr.cy*dy, tr.cx, tr.cy,
				tr.z0 + tr.zx*dx + tr.zy*dy, tr.zx, tr.zy,
				tr.u0 + tr.ux*dx + tr.uy*dy, tr.ux, tr.uy, tr.v0 + tr.vx*dx + tr.vy*dy, tr.vx, tr.vy, float64(2*tr.id + tr.m.channel)} {
				binary.LittleEndian.PutUint32(pix[o+4*i:], math.Float32bits(float32(v)))
			}
		}
	})
	parallel(rows, func(ty int) {
		for k := ty * cols; k < (ty+1)*cols; k++ {
			o := 4 * g.starts[k]
			for i, e := range g.tiles[k] {
				binary.LittleEndian.PutUint32(pix[o+4*i:], uint32(e.slot)|uint32(e.key)<<16)
			}
		}
	})
	if g.data == nil {
		g.data = ui.NewBitmap(img)
	} else {
		g.data.Update(img)
	}
}

// parallel runs fn(0) to fn(n-1) on every core.
func parallel(n int, fn func(int)) {
	workers := min(n, runtime.GOMAXPROCS(0))
	if workers <= 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	var next atomic.Int32
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				fn(i)
			}
		})
	}
	wg.Wait()
}

// bitsFor returns the bits n needs.
func bitsFor(n int) int {
	b := 0
	for n > 1<<b {
		b++
	}
	return b
}

// A triangle is the intersection of three half-planes. Each edge's
// least restrictive X bound occurs at one end of the row interval.
// This also handles thin triangles that miss both endpoint pixel centres.
func (tr *triangle) band(y0, y1 int) (int, int) {
	if tr.left/tileSize == (tr.right-1)/tileSize {
		return tr.left, tr.right
	}
	dy0, dy1 := float64(y0)+.5-tr.y0, float64(y1)-.5-tr.y0
	lo, hi := float64(tr.left), float64(tr.right)
	limit := func(base, x, y float64) {
		w := base + max(dy0*y, dy1*y) + 1e-9
		if x > 0 {
			lo = max(lo, tr.x0-w/x)
		} else if x < 0 {
			hi = min(hi, tr.x0-w/x)
		}
	}
	limit(0, tr.bx, tr.by)
	limit(0, tr.cx, tr.cy)
	limit(1, -tr.bx-tr.cx, -tr.by-tr.cy)
	return int(math.Floor(lo)), int(math.Ceil(hi))
}

// order sorts the triangles nearest first by the nearest depth each
// reaches, which lets the shader stop once nothing left can be nearer.
func (m *meshView) order() {
	m.drawOrder = m.drawOrder[:0]
	for n := range m.tris {
		m.drawOrder = append(m.drawOrder, int32(n))
	}
	slices.SortFunc(m.drawOrder, func(a, b int32) int {
		if d := cmp.Compare(m.tris[b].near, m.tris[a].near); d != 0 {
			return d
		}
		return int(a - b)
	})
}
