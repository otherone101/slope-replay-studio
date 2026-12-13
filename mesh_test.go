package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLocalMeshPlayback(t *testing.T) {
	r := saved(t)
	path := testBundle()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("local Unity data not installed")
	}
	m, err := readBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range r.objects {
		if o.kind >= len(m.models) || m.models[o.kind] == nil {
			t.Fatalf("no mesh for recorded type %d", o.kind)
		}
	}
	for id, n := range map[int]int{ballMesh: 515, dogleg: 151, 0: 3460} {
		if got := len(m.models[id].vertices); got != n {
			t.Fatalf("mesh %d has %d vertices, want %d", id, got, n)
		}
	}
	if len(m.font) < 1000 || len(m.models[slope].levels[0]) != 1024 || len(m.models[slope].levels[5]) != 1 {
		t.Fatal("missing HUD font or stored mip levels")
	}
	a := &player{run: r, rate: 4, mode: 1, meshes: m}
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	render := func(ms float64) []byte {
		a.seek(ms)
		a.panel.Repaint()
		u.Frame()
		pixels := m.pixels.Pix
		var green, red int
		for j := 0; j < len(pixels); j += 4 {
			if pixels[j+1] > 100 {
				green++
			}
			if pixels[j] > 100 {
				red++
			}
		}
		if green < 500 || ms == 124657 && red < 500 {
			t.Fatalf("missing geometry at %v ms, green %d, red %d", ms, green, red)
		}
		return pixels
	}
	first := bytes.Clone(render(19725))
	render(124657)
	render(r.frames[20000].ms)
	if !bytes.Equal(first, render(19725)) {
		t.Error("backward seek changed recorded scene")
	}
}
func BenchmarkMeshPlayback(b *testing.B) {
	r, e := load(testReplay())
	if e != nil {
		b.Fatal(e)
	}
	m, e := readBundle(testBundle())
	if e != nil {
		b.Fatal(e)
	}
	a := &player{run: r, rate: 4, mode: 1, meshes: m, ms: 19725}
	u := ui.NewTester(a.view, 1188, 764)
	defer u.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.ms += 16
		a.panel.Repaint()
		u.Frame()
	}
}

// BenchmarkGPUPrepare times what the CPU does for each frame the GPU
// renderer draws at 1080p: projecting, binning and packing the triangles.
func BenchmarkGPUPrepare(b *testing.B) {
	r := saved(b)
	m, err := readBundle(testBundle())
	if err != nil {
		b.Skip(err)
	}
	g := &meshView{models: m.models}
	i := 0
	for b.Loop() {
		g.prepareGPU(r, r.sample(100000+float64(i%600)*1000/60), 0, 1920, 1080)
		i++
	}
}

func TestSceneCache(t *testing.T) {
	path := t.TempDir() + "/scene.gz"
	data := bytes.Repeat([]byte("scene"), 10000)
	saveScene(path, data)
	got, err := cachedScene(path)
	if err != nil || !bytes.Equal(data, got) {
		t.Fatal("scene did not round trip", err)
	}
	if err = os.Truncate(path, 32); err != nil {
		t.Fatal(err)
	}
	if _, err = cachedScene(path); err == nil {
		t.Fatal("accepted truncated scene")
	}
}
