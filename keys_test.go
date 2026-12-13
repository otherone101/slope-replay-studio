package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// keyBox is the middle of an action's key on the Keys tab.
func keyBox(w, h float32, id string) ui.Point {
	for i, b := range bindings {
		if b.id == id {
			c := keyCell(w, h, i)
			return ui.Point{X: c.X + c.W - 58, Y: c.Y + c.H/2}
		}
	}
	panic(id)
}

func TestKeyBindings(t *testing.T) {
	const w, h = 1188, 764
	path := filepath.Join(t.TempDir(), "settings.json")
	a := &player{run: saved(t), rate: 4, prefsPath: path, prefs: loadSettings(path)}
	u := ui.NewTester(a.view, w, h)
	defer u.Close()

	// I and O set the clip's in and out.
	a.ms = 1000
	u.Key(0, ui.KeyI)
	a.ms = 3000
	u.Key(0, ui.KeyO)
	if !a.marked || a.in != 1000 || a.out != 3000 {
		t.Fatalf("clip %v %v–%v", a.marked, a.in, a.out)
	}

	// The shortcuts key opens the Keys tab.
	u.Key(0, ui.KeySlash)
	if !a.settingsOpen || a.tab != "keys" {
		t.Fatal("slash opens the keys tab", a.settingsOpen, a.tab)
	}
	u.ClickAt(keyBox(w, h, "play"))
	if a.recording != "play" {
		t.Fatal("clicking play's key records", a.recording)
	}
	u.Key(0, ui.KeyP)
	if a.recording != "" || a.prefs.keyFor("play") != (ui.KeyShortcut{Key: ui.KeyP}) {
		t.Fatal("P binds play", a.recording, a.prefs.keyFor("play"))
	}
	u.Key(0, ui.KeyEscape)
	if a.settingsOpen {
		t.Fatal("escape closes settings")
	}
	playing := a.playing
	u.Key(0, ui.KeySpace)
	if a.playing != playing {
		t.Fatal("space still plays")
	}
	u.Key(0, ui.KeyP)
	if a.playing == playing {
		t.Fatal("P does not play")
	}
	a.action("play")

	// A key another action has moves, and the note says from where.
	u.Key(0, ui.KeySlash)
	u.ClickAt(keyBox(w, h, "in"))
	u.Key(0, ui.KeyX)
	if a.prefs.keyFor("in").Key != ui.KeyX || !a.prefs.keyFor("clear").IsZero() || !strings.Contains(a.keyNote, "Clear clip") {
		t.Fatal("X moves to in", a.prefs.keyFor("in"), a.prefs.keyFor("clear"), a.keyNote)
	}
	// Modifiers bind too, Backspace clears and Escape cancels.
	u.ClickAt(keyBox(w, h, "home"))
	u.Key(ui.Shift, ui.KeyH)
	if a.prefs.keyFor("home") != (ui.KeyShortcut{Mods: ui.Shift, Key: ui.KeyH}) || a.prefs.keyFor("hud").Key != ui.KeyH {
		t.Fatal("shift+H", a.prefs.keyFor("home"), a.prefs.keyFor("hud"))
	}
	u.ClickAt(keyBox(w, h, "out"))
	u.Key(0, ui.KeyBackspace)
	if !a.prefs.keyFor("out").IsZero() {
		t.Fatal("backspace clears")
	}
	u.ClickAt(keyBox(w, h, "export"))
	u.Key(0, ui.KeyEscape)
	if a.recording != "" || a.prefs.keyFor("export").Key != ui.KeyE || !a.settingsOpen {
		t.Fatal("escape cancels recording only", a.recording, a.prefs.keyFor("export"), a.settingsOpen)
	}
	if got := loadSettings(path); !reflect.DeepEqual(got.Keys, a.prefs.Keys) || len(got.Keys) != 5 {
		t.Fatalf("saved keys %v, read %v", a.prefs.Keys, got.Keys)
	}
	a.ms = 5000
	u.Key(ui.Shift, ui.KeyH)
	if a.ms != 0 {
		t.Fatal("shift+H goes home", a.ms)
	}

	// Reset gives the defaults back.
	u.Key(0, ui.KeySlash)
	r := resetKeysButton(w, h)
	u.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if a.prefs.Keys != nil || a.prefs.keyFor("play").Key != ui.KeySpace || a.prefs.keyFor("clear").Key != ui.KeyX {
		t.Fatal("reset", a.prefs.Keys)
	}
	if got := loadSettings(path); len(got.Keys) != 0 {
		t.Fatal("reset saved", got.Keys)
	}
}

// TestKeyDefaults checks every default key reads and none repeats.
func TestKeyDefaults(t *testing.T) {
	seen := map[ui.KeyShortcut]string{}
	for _, b := range bindings {
		k := defaultKey(b.id)
		if k.IsZero() {
			t.Errorf("%s: %q reads as no key", b.id, b.def)
		}
		if other, ok := seen[k]; ok {
			t.Errorf("%s and %s share %s", b.id, other, k)
		}
		seen[k] = b.id
	}
	// A file's keys that are not actions or keys are dropped.
	if got := cleanKeys(map[string]string{"play": "Nope+Q", "fly": "F", "in": "Ctrl+Shift+K", "out": ""}); !reflect.DeepEqual(got, map[string]string{"in": "Ctrl+Shift+k", "out": ""}) {
		t.Fatal(got)
	}
}

// TestPlaybackCap checks playback draws at the settings' frame cap.
func TestPlaybackCap(t *testing.T) {
	for _, tc := range []struct {
		rate string
		want int
	}{{"display", 60}, {"144", 144}, {"240", 240}} {
		a := &player{run: saved(t), rate: 4, prefs: defaultSettings()}
		a.prefs.Playback = tc.rate
		u := ui.NewTester(a.view, 820, 500)
		a.action("play")
		u.Advance(100 * time.Millisecond)
		a.bench = &benchStats{}
		u.Advance(time.Second)
		got := a.bench.frames
		u.Close()
		if got < tc.want*9/10 || got > tc.want*11/10 {
			t.Errorf("%s: %d frames in a second", tc.rate, got)
		}
	}
}
