package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTransport(t *testing.T) {
	a := &player{run: saved(t), rate: 4}
	u := ui.NewTester(a.view, 1100, 700)
	defer u.Close()
	u.ClickAt(ui.Point{X: 550, Y: 662})
	u.Advance(240 * time.Millisecond)
	if !a.playing || math.Abs(a.ms-240) > 40 {
		t.Fatalf("play %.1f %v", a.ms, a.playing)
	}
	u.Key(0, ui.KeySpace)
	paused := a.ms
	u.Advance(time.Second)
	if a.playing || a.ms != paused {
		t.Fatal("pause")
	}
	u.Key(0, ui.KeyHome)
	u.Key(0, ui.KeyRight)
	if a.ms != 38 {
		t.Fatal("step", a.ms)
	}
	u.Key(0, ui.KeyLeft)
	if a.ms != 0 {
		t.Fatal("back", a.ms)
	}
	u.Drag(ui.Point{X: 24, Y: 615}, ui.Point{X: 550, Y: 615})
	if math.Abs(a.ms-a.run.end()/2) > 1 || a.playing {
		t.Fatal("seek", a.ms)
	}
	u.Key(0, ui.KeyUp)
	u.Key(0, ui.KeyC)
	u.Key(0, ui.KeyH)
	if a.mode != 1 || !a.hidden || rates[a.rate] != 1.5 {
		t.Fatal("shortcuts")
	}
	// The quick menu's camera row.
	u.ClickAt(ui.Point{X: 1040, Y: 30})
	if !a.menuOpen {
		t.Fatal("menu click")
	}
	u.ClickAt(ui.Point{X: 956, Y: 139})
	if a.mode != 2 || a.menuOpen {
		t.Fatal("camera click")
	}
	u.Key(0, ui.KeyEnd)
	if a.ms != a.run.end() || a.playing {
		t.Fatal("end")
	}
	u.Key(0, ui.KeySpace)
	u.Advance(200 * time.Millisecond)
	if math.Abs(a.ms-300) > 45 {
		t.Fatal("restart at 1.5x", a.ms)
	}
}

func TestInterpolation(t *testing.T) {
	r := saved(t)
	a, b := r.frames[5550], r.frames[5551]
	m := r.sample((a.ms + b.ms) / 2)
	if m.speed != (a.speed+b.speed)/2 || b.speed >= 0 || m.ball.z != (a.ball.z+b.ball.z)/2 || math.Abs(m.spin.v.dot(m.spin.v)+m.spin.w*m.spin.w-1) > 1e-6 {
		t.Fatal(m)
	}
}

func TestLoop(t *testing.T) {
	r, err := decode(fixture())
	if err != nil {
		t.Fatal(err)
	}
	a := &player{run: r, rate: 4}
	a.seek(10)
	a.action("in")
	a.seek(80)
	a.action("out")
	if a.ms != 10 || a.out != 80 {
		t.Fatal("loop markers")
	}
	a.action("play")
	now := time.Unix(0, 0)
	a.tick(now)
	a.tick(now.Add(165 * time.Millisecond))
	if a.ms != 35 || !a.playing {
		t.Fatal("loop wrap", a.ms)
	}
	a.seek(95)
	if a.marked {
		t.Fatal("seek did not leave loop")
	}
}

func TestFileSelectionResult(t *testing.T) {
	// Simulate the asynchronous picker response without invoking a system dialog.
	path := filepath.Join(t.TempDir(), "example.rply")
	if err := os.WriteFile(path, fixture(), 0600); err != nil {
		t.Fatal(err)
	}
	a := &player{rate: 4}
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	deliver := func(r *replay, err error) {
		a.opening = make(chan result, 1)
		a.opening <- result{r, err}
		a.panel.Repaint()
		u.Frame()
	}
	deliver(load(path))
	if a.run == nil || a.run.name != "example.rply" || a.playing {
		t.Fatal("file selection failed", a.message)
	}
	original := a.run
	deliver(load(path + ".missing"))
	if a.run != original || a.message == "" {
		t.Fatal("lost recording on load failure")
	}
}

func TestStatsPanel(t *testing.T) {
	a := &player{run: saved(t), rate: 4, mode: 1, ms: 19725}
	u := ui.NewTester(a.view, 1188, 764)
	defer u.Close()
	u.Key(0, ui.KeyS)
	if !a.stats || a.ms != 19725 {
		t.Fatal("stats changed playback")
	}
	u.Key(0, ui.KeyEscape)
	if a.stats {
		t.Fatal("dismiss")
	}
	u.ClickAt(ui.Point{X: 1129, Y: 30})
	u.ClickAt(ui.Point{X: 1044, Y: 207})
	if !a.stats {
		t.Fatal("stats click")
	}
}
