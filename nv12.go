package main

import (
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// rgbaToNV12 converts opaque RGBA pixels, w×h with even sizes, to NV12 of
// BT.709 in the limited range, as H.264 carries them: a plane of luma,
// then one of the chroma of each 2×2 block, interleaved Cb, Cr. Encoders
// on the GPUs take NV12 as it is, so ffmpeg converts nothing, and it is
// 1.5 bytes a pixel through the pipe rather than 4. The rows are
// converted on all cores.
func rgbaToNV12(dst, src []byte, w, h int) {
	pairs := h / 2
	workers := max(1, min(runtime.GOMAXPROCS(0), pairs))
	var wg sync.WaitGroup
	for k := range workers {
		from, to := pairs*k/workers, pairs*(k+1)/workers
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := from; p < to; p++ {
				nv12Pair(dst, src, w, h, p)
			}
		}()
	}
	wg.Wait()
}

// The BT.709 coefficients in the limited range, scaled by 2^16, for
// values of 0 to 255: Y = 16 + 219/255 (Kr R + Kg G + Kb B), and Cb and Cr
// 128 + 224/255 of (B - Y) / 1.8556 and (R - Y) / 1.5748.
const (
	yR, yG, yB    = 11966, 40254, 4064
	cbR, cbG, cbB = -6596, -22189, 28784
	crR, crG, crB = 28784, -26145, -2639
)

// nv12Pair converts the pair of rows p, and their row of chroma.
func nv12Pair(dst, src []byte, w, h, p int) {
	stride := 4 * w
	r0 := src[2*p*stride : (2*p+1)*stride]
	r1 := src[(2*p+1)*stride : (2*p+2)*stride]
	l0 := dst[2*p*w : (2*p+1)*w]
	l1 := dst[(2*p+1)*w : (2*p+2)*w]
	c := dst[w*h+p*w : w*h+(p+1)*w]
	for x := 0; x+1 < w; x += 2 {
		i := 4 * x
		ar, ag, ab := int32(r0[i]), int32(r0[i+1]), int32(r0[i+2])
		br, bg, bb := int32(r0[i+4]), int32(r0[i+5]), int32(r0[i+6])
		cr, cg, cb := int32(r1[i]), int32(r1[i+1]), int32(r1[i+2])
		dr, dg, db := int32(r1[i+4]), int32(r1[i+5]), int32(r1[i+6])
		l0[x] = byte((16<<16 + yR*ar + yG*ag + yB*ab + 1<<15) >> 16)
		l0[x+1] = byte((16<<16 + yR*br + yG*bg + yB*bb + 1<<15) >> 16)
		l1[x] = byte((16<<16 + yR*cr + yG*cg + yB*cb + 1<<15) >> 16)
		l1[x+1] = byte((16<<16 + yR*dr + yG*dg + yB*db + 1<<15) >> 16)
		// The block's mean colour gives its chroma.
		sr, sg, sb := ar+br+cr+dr, ag+bg+cg+dg, ab+bb+cb+db
		c[x] = clamp8((128<<18 + cbR*sr + cbG*sg + cbB*sb + 1<<17) >> 18)
		c[x+1] = clamp8((128<<18 + crR*sr + crG*sg + crB*sb + 1<<17) >> 18)
	}
}

func clamp8(v int32) byte {
	return byte(max(0, min(255, v)))
}

// nv12Shader draws an exported frame, rendered into a canvas, as NV12
// packed four bytes a pixel: an output w/4 pixels wide and 3h/2 high whose
// bytes, read back, are the frame's NV12. The GPU converts it with the
// same integer rounding as rgbaToNV12, and reads back 1.5 bytes a pixel
// rather than 4.
var nv12Shader = shader.MustCompile(`package main

var Height float

func texel(x float, y float) vec4 {
	return image0At(vec2(x+0.5, y+0.5))
}

func luma(x float, y float) float {
	c := texel(x, y) * 255
	return floor(16 + (11966*c.r+40254*c.g+4064*c.b)/65536 + 0.5) / 255
}

func cb(x float, y float) float {
	s := (texel(x, y) + texel(x+1, y) + texel(x, y+1) + texel(x+1, y+1)) * 255
	return clamp(floor(128 + (-6596*s.r-22189*s.g+28784*s.b)/262144 + 0.5), 0, 255) / 255
}

func cr(x float, y float) float {
	s := (texel(x, y) + texel(x+1, y) + texel(x, y+1) + texel(x+1, y+1)) * 255
	return clamp(floor(128 + (28784*s.r-26145*s.g-2639*s.b)/262144 + 0.5), 0, 255) / 255
}

func Fragment(dst vec4, pos vec2) vec4 {
	x := floor(pos.x) * 4
	y := floor(pos.y)
	if y < Height {
		return vec4(luma(x, y), luma(x+1, y), luma(x+2, y), luma(x+3, y))
	}
	row := (y - Height) * 2
	return vec4(cb(x, row), cr(x, row), cb(x+2, row), cr(x+2, row))
}
`)

// packer draws an export's frames as packed NV12 (nv12Shader).
type packer struct {
	canvas *ui.Canvas
	w, h   int
}

// pack draws the frame that frame paints into the canvas, then the canvas
// as NV12 over the output.
func (k *packer) pack(p *ui.Painter, frame func(cp *ui.Painter, r ui.Rect)) {
	k.canvas.Draw(p, func(cp *ui.Painter) {
		frame(cp, rect(0, 0, float32(k.w), float32(k.h)))
	})
	nv12Shader.Draw(p, rect(0, 0, float32(k.w/4), float32(k.h*3/2)), shader.Options{
		Uniforms: map[string]any{"Height": float32(k.h)},
		Images:   [4]*ui.Bitmap{k.canvas.Bitmap()},
	})
}

var (
	packOnce sync.Once
	packOK   bool
)

// gpuPacks reports whether this machine's GPU renderer packs NV12 right:
// once, it packs a test pattern and compares it with rgbaToNV12's. Where
// it does not, as a driver blending what it should copy, exports convert
// on the CPU.
func gpuPacks() bool {
	packOnce.Do(func() {
		const w, h = 32, 16
		pattern := func(p *ui.Painter, _ ui.Rect) {
			for i := range 8 {
				for j := range 4 {
					p.Fill(rect(float32(i*4), float32(j*4), 4, 4), s.RGB(uint8(i*36), uint8(j*80), uint8(255-i*30-j*7)), 0)
				}
			}
		}
		view := func(packed bool) func(render.Frame) {
			return func(render.Frame) {
				k := &packer{canvas: ui.NewCanvas(w, h), w: w, h: h}
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					if packed {
						k.pack(p, pattern)
					} else {
						pattern(p, r)
					}
				})
			}
		}
		o := render.Options{Renderer: render.GPU}
		rgba, err := render.Still(render.Composition{Width: w, Height: h, Frames: 1, View: view(false)}, 0, o)
		if err != nil {
			return
		}
		got, err := render.Still(render.Composition{Width: w / 4, Height: h * 3 / 2, Frames: 1, Transparent: true, View: view(true)}, 0, o)
		if err != nil || len(got.Pix) != w*h*3/2 {
			return
		}
		want := make([]byte, w*h*3/2)
		rgbaToNV12(want, rgba.Pix, w, h)
		for i := range want {
			if d := int(got.Pix[i]) - int(want[i]); d > 1 || d < -1 {
				log.Printf("export: the GPU packs NV12 wrong (byte %d: %d, want %d); converting on the CPU", i, got.Pix[i], want[i])
				return
			}
		}
		packOK = true
	})
	return packOK
}
