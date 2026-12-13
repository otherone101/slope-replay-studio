package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsPanel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a := &player{run: saved(t), rate: 4, prefsPath: path, prefs: loadSettings(path)}
	u := ui.NewTester(a.view, 1188, 764)
	defer u.Close()
	if !reflect.DeepEqual(a.prefs, defaultSettings()) || a.prefs.Resolution != "1080" || a.prefs.FPS != "60" {
		t.Fatalf("defaults %+v", a.prefs)
	}
	u.Key(0, ui.KeyComma)
	if !a.settingsOpen {
		t.Fatal("comma opens settings")
	}
	// The renderer's right arrow, then the export size's left one.
	row := settingsRow(1188, 764, 0)
	u.ClickAt(ui.Point{X: row.X + row.W - 28, Y: row.Y + row.H/2})
	row = settingsRow(1188, 764, 4)
	u.ClickAt(ui.Point{X: row.X + row.W - 280, Y: row.Y + row.H/2})
	if a.prefs.Renderer != "gpu" || a.prefs.Resolution != "720" || !a.settingsOpen {
		t.Fatalf("cycling %+v", a.prefs)
	}
	if w, h, fps := a.prefs.exportSize(); w != 1280 || h != 720 || fps != 60 {
		t.Fatal("export size", w, h, fps)
	}
	if got := loadSettings(path); !reflect.DeepEqual(got, a.prefs) {
		t.Fatalf("saved %+v, loaded %+v", a.prefs, got)
	}
	u.ClickAt(ui.Point{X: 20, Y: 20}) // outside the panel
	if a.settingsOpen {
		t.Fatal("click outside closes settings")
	}
	// A damaged file keeps the defaults for what it gets wrong.
	os.WriteFile(path, []byte(`{"renderer":"cpu","exportFPS":"7"}`), 0o644)
	if got := loadSettings(path); got.Renderer != "cpu" || got.FPS != "60" {
		t.Fatalf("partial file %+v", got)
	}
}

func TestControlsFade(t *testing.T) {
	a := &player{run: saved(t), rate: 4, prefs: defaultSettings()}
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	u.Frame()
	if a.fade != 1 {
		t.Fatal("controls start shown")
	}
	u.Advance(2 * time.Second)
	if a.fade != 1 {
		t.Fatal("faded early", a.fade)
	}
	u.Advance(1200 * time.Millisecond)
	if a.fade <= 0 || a.fade >= 1 {
		t.Fatal("not fading", a.fade)
	}
	u.Advance(time.Second)
	if a.fade != 0 {
		t.Fatal("not hidden", a.fade)
	}
	// Clicks still work with the controls hidden, and bring them back.
	u.ClickAt(ui.Point{X: 410, Y: 462})
	if !a.playing || a.fade != 1 {
		t.Fatal("hidden play button", a.playing, a.fade)
	}
	a.prefs.HideAfter = "never"
	u.MoveTo(ui.Point{X: 300, Y: 300})
	a.playing = false
	u.Advance(5 * time.Second)
	if a.fade != 1 {
		t.Fatal("never hide", a.fade)
	}
}

// The input keys follow InputDisplay.SetTransparency: a held key solid
// green, the others dark green at 150/255.
func TestKeyColors(t *testing.T) {
	r := saved(t)
	ms := -1.
	for _, f := range r.frames[2000:] {
		if f.keys == 2 {
			ms = f.ms
			break
		}
	}
	if ms < 0 {
		t.Fatal("no frame holding D")
	}
	a := &player{run: r, rate: 4, ms: ms, prefs: defaultSettings()}
	const W, H = 1200, 700
	u := ui.NewTester(a.view, W, H)
	defer u.Close()
	u.Advance(5 * time.Second) // the controls fade away
	img := u.Image()
	k := float32(min(W/600., H/700.))
	edge := func(x float32) (r, g, b uint8) {
		c := img.RGBAAt(int(W-10*k+x*k+k), int(H-10*k-25*k))
		return c.R, c.G, c.B
	}
	if r, g, b := edge(-50); r > 20 || g < 240 || b > 20 {
		t.Fatalf("held D edge %d %d %d", r, g, b)
	}
	if r, g, b := edge(-170); r > 20 || g > 140 || g < 40 || b > 20 {
		t.Fatalf("released A edge %d %d %d", r, g, b)
	}
}
