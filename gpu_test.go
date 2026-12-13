package main

import (
	"bytes"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func localMeshes(t *testing.T) *meshView {
	t.Helper()
	if _, err := os.Stat(testBundle()); err != nil {
		t.Skip("local Unity data not installed")
	}
	m, err := readBundle(testBundle())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// differing counts the pixels whose colour differs by more than 8.
func differing(a, b []byte) int {
	n := 0
	for i := 0; i+3 < len(a) && i+3 < len(b); i += 4 {
		for c := range 3 {
			if d := int(a[i+c]) - int(b[i+c]); d > 8 || d < -8 {
				n++
				break
			}
		}
	}
	return n
}

// packed returns img's pixels in rows of 4×width bytes.
func packed(img *image.RGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]byte, 0, 4*w*h)
	for y := range h {
		o := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
		out = append(out, img.Pix[o:o+4*w]...)
	}
	return out
}

func softwareFrame(m *meshView, r *replay, f frame, mode, w, h int) []byte {
	c := &meshView{models: m.models}
	c.pixels = image.NewRGBA(image.Rect(0, 0, w, h))
	c.depth = make([]float32, w*h)
	c.render(r, f, mode, w, h)
	return c.pixels.Pix
}

// The GPU renderer's shader, run by MyGo's CPU interpreter, draws what
// the software rasterizer draws.
func TestGPUShaderMatchesRasterizer(t *testing.T) {
	r := saved(t)
	m := localMeshes(t)
	const W, H = 200, 130
	g := &meshView{models: m.models}
	var f frame
	var box ui.Element
	u := ui.NewTester(func() {
		box = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, rr ui.Rect) { g.drawGPU(p, rr, r, f, 1) })
	}, W, H)
	defer u.Close()
	for _, ms := range []float64{20000, 300000, 600000} {
		f = r.sample(ms)
		box.Repaint()
		u.Frame()
		got := packed(u.Image())
		if bad := differing(got, softwareFrame(m, r, f, 1, W, H)); bad > W*H/100 {
			t.Fatalf("at %v ms %d of %d pixels differ", ms, bad, W*H)
		}
	}
}

// On a real GPU (Vulkan, with no window), at full size.
func TestGPURendererOnDevice(t *testing.T) {
	r := saved(t)
	m := localMeshes(t)
	const W, H = 1188, 764
	for _, ms := range []float64{20000, 120000, 450000} {
		f := r.sample(ms)
		g := &meshView{models: m.models}
		comp := render.Composition{Width: W, Height: H, Frames: 1, View: func(render.Frame) {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, rr ui.Rect) { g.drawGPU(p, rr, r, f, 1) })
		}}
		var used string
		img, err := render.Still(comp, 0, render.Options{Renderer: render.GPU, Progress: func(p render.Progress) { used = p.Renderer }})
		if err != nil {
			t.Skip("no GPU renderer:", err)
		}
		if bad := differing(packed(img), softwareFrame(m, r, f, 1, W, H)); bad > W*H/200 {
			t.Fatalf("%s at %v ms: %d of %d pixels differ", used, ms, bad, W*H)
		}
	}
}

// A clip exports to an MP4 of the frames it should have, with whichever
// encoder this machine has, and a cancelled export leaves no file.
func TestExportClip(t *testing.T) {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	m := localMeshes(t)
	for _, c := range []struct{ renderer, encoder, fps string }{{"auto", "auto", "30"}, {"cpu", "x264", "30"}, {"auto", "auto", "240"}} {
		a := &player{run: saved(t), rate: 4, mode: 1, meshes: m, prefs: defaultSettings()}
		a.prefs.Renderer, a.prefs.Encoder, a.prefs.Resolution, a.prefs.FPS = c.renderer, c.encoder, "720", c.fps
		path := filepath.Join(t.TempDir(), "clip.mp4")
		job := a.newExport(path, 100000, 100500)
		if err := job.encode(); err != nil {
			t.Fatal(c, err)
		}
		out, err := exec.Command(ffprobe, "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries",
			"stream=codec_name,width,height,r_frame_rate,nb_read_frames", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.Split(strings.TrimSpace(string(out)), ",")
		n, _ := strconv.Atoi(fields[len(fields)-1])
		if fields[0] != "h264" || fields[1] != "1280" || fields[2] != "720" || fields[3] != c.fps+"/1" || n != job.frames {
			t.Fatalf("%v: got %s, want %d frames", c, out, job.frames)
		}
		_, renderer, enc := job.status()
		t.Logf("%v: %d frames drawn on %s, encoded with %s", c, n, renderer, enc)
	}
	a := &player{run: saved(t), rate: 4, meshes: m, prefs: defaultSettings()}
	path := filepath.Join(t.TempDir(), "cancel.mp4")
	job := a.newExport(path, 0, a.run.end())
	job.cancel()
	if err := job.encode(); err != errCancelled {
		t.Fatal("cancel", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("cancelled export left a file")
	}
}

// TestExportFallsBackToX264 checks that an export whose GPU encoder
// fails is encoded with x264 instead.
func TestExportFallsBackToX264(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	saved0 := bestEncoder(ffmpeg)
	defer func() { best = saved0 }()
	best = encoder{name: "broken", label: "Broken (GPU)", output: func(int, int, string) []string { return []string{"-c:v", "no_such_encoder"} }}
	a := &player{run: saved(t), rate: 4, prefs: defaultSettings()}
	a.prefs.Resolution, a.prefs.FPS = "720", "30"
	job := a.newExport(filepath.Join(t.TempDir(), "clip.mp4"), 1000, 1200)
	if err := job.encode(); err != nil {
		t.Fatal(err)
	}
	if _, _, enc := job.status(); enc != "x264 (CPU)" || !job.x264 {
		t.Fatal("encoded with", enc)
	}
}

// TestNV12OnGPU checks that the NV12 the GPU packs for an export is the
// NV12 the CPU converts the same frame to, within one level.
func TestNV12OnGPU(t *testing.T) {
	m := localMeshes(t)
	a := &player{run: saved(t), rate: 4, mode: 1, meshes: m, prefs: defaultSettings()}
	a.prefs.Resolution = "720"
	job := a.newExport("", 120000, 121000)
	o := render.Options{Renderer: render.GPU}
	rgba, err := render.Still(job.composition(true, false), 10, o)
	if err != nil {
		t.Skip("no GPU renderer:", err)
	}
	nv12, err := render.Still(job.composition(true, true), 10, o)
	if err != nil {
		t.Fatal(err)
	}
	w, h := job.width, job.height
	want := make([]byte, w*h*3/2)
	rgbaToNV12(want, rgba.Pix, w, h)
	if len(nv12.Pix) != len(want) {
		t.Fatalf("%d bytes, want %d", len(nv12.Pix), len(want))
	}
	off := 0
	for i := range want {
		if d := int(nv12.Pix[i]) - int(want[i]); d > 1 || d < -1 {
			if off++; off < 5 {
				t.Errorf("byte %d (%s): %d, want %d", i, map[bool]string{true: "luma", false: "chroma"}[i < w*h], nv12.Pix[i], want[i])
			}
		}
	}
	if off > 0 {
		t.Fatalf("%d of %d bytes off by more than one", off, len(want))
	}
	if !gpuPacks() {
		t.Fatal("the self-check finds the GPU packing wrong")
	}
}

// TestRGBAToNV12 checks the conversion's BT.709 limited-range values.
func TestRGBAToNV12(t *testing.T) {
	for _, c := range []struct{ r, g, b, y, u, v byte }{
		{0, 0, 0, 16, 128, 128}, {255, 255, 255, 235, 128, 128},
		{255, 0, 0, 63, 102, 240}, {0, 255, 0, 173, 42, 26}, {0, 0, 255, 32, 240, 118},
	} {
		src := bytes.Repeat([]byte{c.r, c.g, c.b, 255}, 4)
		dst := make([]byte, 6)
		rgbaToNV12(dst, src, 2, 2)
		if dst[0] != c.y || dst[3] != c.y || dst[4] != c.u || dst[5] != c.v {
			t.Errorf("%v: got %v", c, dst)
		}
	}
}
