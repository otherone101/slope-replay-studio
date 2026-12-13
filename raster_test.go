package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

// The span of each row must hold exactly the pixel centres an edge test
// accepts, so shared edges leave no cracks between triangles.
func TestSpanMatchesEdgeTest(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	m := &meshView{}
	c := camera{cx: 50, cy: 50, focal: 50}
	for n := 0; n < 2000; n++ {
		v := func() vertex {
			return vertex{vec{rng.Float64()*4 - 2, rng.Float64()*4 - 2, 1 + rng.Float64()*3}, rng.Float64(), rng.Float64()}
		}
		m.tris = m.tris[:0]
		m.project(c, 0, v(), v(), v(), 100, 100)
		if len(m.tris) == 0 {
			continue
		}
		tr := &m.tris[0]
		for y := tr.top; y < tr.bottom; y++ {
			yc := float64(y) + .5
			lo, hi := tr.span(yc)
			for x := tr.left; x < tr.right; x++ {
				dx, dy := float64(x)+.5-tr.x0, yc-tr.y0
				wb, wc := tr.bx*dx+tr.by*dy, tr.cx*dx+tr.cy*dy
				inside := wb >= -1e-9 && wc >= -1e-9 && 1-wb-wc >= -1e-9
				if inside != (x >= lo && x < hi) {
					// Allow disagreement only within rounding of an edge.
					if min(abs(wb), abs(wc), abs(1-wb-wc)) > 1e-7 {
						t.Fatalf("triangle %d row %d pixel %d: edge test %v, span [%d, %d)", n, y, x, inside, lo, hi)
					}
				}
			}
		}
	}
}

func abs(x float64) float64 { return max(x, -x) }

// GL_LINEAR_MIPMAP_NEAREST rounds the level of detail to the nearest level.
func TestMipLevel(t *testing.T) {
	for _, c := range []struct {
		rho  float64
		want int
	}{{.5, 0}, {1, 0}, {1.41, 0}, {1.42, 1}, {2, 1}, {2.82, 1}, {2.84, 2}, {8, 3}, {16, 4}, {32, 5}, {1000, 5}} {
		if got := mipLevel(c.rho * c.rho); got != c.want {
			t.Errorf("rho %v: level %d, want %d", c.rho, got, c.want)
		}
	}
}

// Sampling repeats with the texture's period at every level and returns
// the stored texel at texel centres.
func TestSampleRepeats(t *testing.T) {
	m := &mesh{}
	for level := range m.levels {
		side := 32 >> level
		m.levels[level] = make([]byte, side*side)
		for i := range m.levels[level] {
			m.levels[level][i] = byte(i*37 + level)
		}
	}
	for level := range m.levels {
		texel := float64(int(1) << level)
		side := 32 >> level
		for _, p := range [][2]int{{0, 0}, {3 % side, 1 % side}, {side - 1, side - 1}} {
			u, v := (float64(p[0])+.5)*texel, (float64(p[1])+.5)*texel
			want := m.levels[level][p[1]*side+p[0]]
			for _, shift := range []float64{0, 32, -32, -640, 3200} {
				if got := m.sample(u+shift, v-shift, level); got != want {
					t.Fatalf("level %d texel %v shift %v: %d, want %d", level, p, shift, got, want)
				}
			}
		}
	}
}

// keyUp must round up to a bfloat16 the shader decodes to at least v.
func TestKeyUp(t *testing.T) {
	decode := func(k uint16) float64 { return float64(math.Float32frombits(uint32(k) << 16)) }
	rng := rand.New(rand.NewPCG(3, 4))
	for range 100000 {
		v := math.Exp2(rng.Float64()*14 - 13)
		k := keyUp(v)
		if decode(k) < v || decode(k-1) >= v*(1+1e-6) {
			t.Fatalf("keyUp(%g) = %#x decodes to %g", v, k, decode(k))
		}
	}
}
