package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The window counts each frame it presents, and only the last second's
// count.
func TestFrameWindow(t *testing.T) {
	a := &player{}
	start := time.Now()
	for i := 0; i < 30; i++ {
		if n := a.countFrame(start.Add(time.Duration(i) * time.Second / 30)); n != i+1 {
			t.Fatalf("frame %d counted %d in the last second", i+1, n)
		}
	}
	// Half a second later, only the frames of the last second count.
	if n := a.countFrame(start.Add(1500 * time.Millisecond)); n != 15 {
		t.Fatalf("window counted %d, want 15", n)
	}
	// A second of idleness empties the window but not the total.
	if n := a.countFrame(start.Add(2500 * time.Millisecond)); n != 1 {
		t.Fatalf("window counted %d after a gap, want 1", n)
	}
	if a.frames != 32 {
		t.Fatalf("total %d, want 32", a.frames)
	}
}

func TestGrouped(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := grouped(in); got != want {
			t.Fatalf("grouped(%d) = %q, want %q", in, got, want)
		}
	}
}

// Drawing the window counts its frames, and the readout shows them.
func TestFrameCountDraws(t *testing.T) {
	a := frameTestPlayer()
	a.prefs.FrameTime = "on"
	u := ui.NewTester(a.view, 1100, 700)
	defer u.Close()
	u.Frame()
	first := a.frames
	if first < 1 || a.window != first {
		t.Fatalf("first frame counted %d, window %d", first, a.window)
	}
	a.panel.Repaint()
	u.Frame()
	if a.frames != first+1 || a.window != a.frames {
		t.Fatalf("counted %d frames, window %d, want %d", a.frames, a.window, first+1)
	}
	if note, want := a.frameNote(), grouped(a.frames)+" drawn"; !strings.Contains(note, "in the last second") || !strings.Contains(note, want) {
		t.Fatalf("readout %q does not show %q", note, want)
	}
}

// Paused, the last-second count still falls as its frames age out of it.
func TestPausedCountFalls(t *testing.T) {
	a := frameTestPlayer()
	a.prefs.FrameTime = "on"
	u := ui.NewTester(a.view, 1100, 700)
	defer u.Close()
	for i := 0; i < 3; i++ {
		a.panel.Repaint()
		u.Frame()
	}
	if a.frames < 3 || a.window != a.frames {
		t.Fatalf("counted %d frames, window %d", a.frames, a.window)
	}
	before := a.frames
	u.Advance(1100 * time.Millisecond)
	if a.frames <= before {
		t.Fatal("the paused window did not redraw as frames aged out")
	}
	if a.window >= before {
		t.Fatalf("window counted %d of the %d frames before the second passed", a.window, before)
	}
	if last := a.recent[len(a.recent)-1]; last.Sub(a.recent[0]) > time.Second {
		t.Fatal("the window spans more than a second")
	}
}

func frameTestPlayer() *player {
	f := frame{score: 1644, fov: 60, spin: quat{w: 1}, look: quat{w: 1}}
	end := f
	end.ms = 10000
	return &player{run: &replay{frames: []frame{f, end}}, rate: 4, prefs: defaultSettings()}
}

func TestFrameReadoutLeavesHUDClear(t *testing.T) {
	a := frameTestPlayer()
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	u.Frame()
	img := u.Image()
	// At minimum window size the telemetry ends at y=86.
	hud := bytes.Clone(img.Pix[:86*img.Stride])
	a.prefs.FrameTime = "on"
	a.panel.Repaint()
	u.Frame()
	if !bytes.Equal(hud, u.Image().Pix[:len(hud)]) {
		t.Fatal("frame readout covers the replay HUD")
	}
}

func TestPausedCountSettles(t *testing.T) {
	a := frameTestPlayer()
	a.prefs.FrameTime = "on"
	a.prefs.HideAfter = "never"
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	for range 10 {
		a.panel.Repaint()
		u.Frame()
		u.Advance(50 * time.Millisecond)
	}
	u.Advance(2 * time.Second)
	before := a.frames
	u.Advance(3 * time.Second)
	if draws := a.frames - before; draws != 3 || a.window != 1 {
		t.Fatalf("idle for three seconds: %d redraws, %d in last second, want 3 and 1", draws, a.window)
	}
}
