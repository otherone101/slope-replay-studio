package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// binding is an action the keyboard runs, its name and its key by default,
// as an accelerator ("Space", "CmdOrCtrl+O"). The settings' Keys tab
// rebinds them.
type binding struct{ id, label, def string }

var bindings = []binding{
	{"play", "Play / pause", "Space"},
	{"prev", "Previous frame", "Left"},
	{"next", "Next frame", "Right"},
	{"back", "Back 5 seconds", "J"},
	{"ahead", "Forward 5 seconds", "L"},
	{"home", "Go to start", "Home"},
	{"end", "Go to end", "End"},
	{"faster", "Faster", "Up"},
	{"slower", "Slower", "Down"},
	{"reset", "Normal speed", "1"},
	{"in", "Set clip in", "I"},
	{"out", "Set clip out", "O"},
	{"clear", "Clear clip", "X"},
	{"export", "Export clip", "E"},
	{"open", "Open replay", "CmdOrCtrl+O"},
	{"view", "Next camera", "C"},
	{"hud", "Game HUD", "H"},
	{"stats", "Run stats", "S"},
	{"fullscreen", "Full screen", "F11"},
	{"menu", "Quick menu", "M"},
	{"settings", "Settings", ","},
	{"help", "Show shortcuts", "/"},
	{"dismiss", "Close / dismiss", "Escape"},
}

func parseKey(acc string) ui.KeyShortcut {
	k, err := ui.ParseKeyShortcut(acc)
	if err != nil {
		return ui.KeyShortcut{}
	}
	return k
}

func defaultKey(id string) ui.KeyShortcut {
	for _, b := range bindings {
		if b.id == id {
			return parseKey(b.def)
		}
	}
	return ui.KeyShortcut{}
}

// keyFor returns the key bound to an action, none if the user cleared it.
func (c settings) keyFor(id string) ui.KeyShortcut {
	if acc, ok := c.Keys[id]; ok {
		return parseKey(acc)
	}
	return defaultKey(id)
}

// keyText writes the key bound to an action as a menu does, "—" for none.
func (c settings) keyText(id string) string {
	if k := c.keyFor(id); !k.IsZero() {
		return k.String()
	}
	return "—"
}

// bind binds k to the action id, "" clearing it, and takes it from any
// other action that had it, whose name it returns.
func (c *settings) bind(id string, k ui.KeyShortcut) (took string) {
	keys := map[string]string{}
	for _, b := range bindings {
		other := c.keyFor(b.id)
		if b.id != id && !k.IsZero() && other == k {
			other, took = ui.KeyShortcut{}, b.label
		}
		if b.id == id {
			other = k
		}
		// Only what differs from the defaults is kept, so new defaults
		// reach those who did not change them.
		if other != defaultKey(b.id) {
			keys[b.id] = other.Accelerator()
		}
	}
	c.Keys = keys
	return took
}

// cleanKeys keeps the keys a settings file binds that are actions and
// read as keys.
func cleanKeys(read map[string]string) map[string]string {
	var c settings
	for _, b := range bindings {
		if acc, ok := read[b.id]; ok {
			if k, err := ui.ParseKeyShortcut(acc); err == nil {
				c.bind(b.id, k)
			}
		}
	}
	return c.Keys
}

// keyState names the keys bound, which the window's shortcuts are made
// from anew as it changes, and none while a key is being recorded.
func (a *player) keyState() string {
	if a.recording != "" {
		return "recording"
	}
	var b strings.Builder
	for _, it := range bindings {
		fmt.Fprintf(&b, "%s=%s;", it.id, a.prefs.keyFor(it.id).Accelerator())
	}
	return b.String()
}

// shortcuts makes the window's shortcuts from the bindings.
func (a *player) shortcuts() {
	a.keys = ui.NewSignal(a.keyState())
	ui.DynamicOn(a.keys.Get, func(string) {
		if a.recording != "" {
			return
		}
		for _, b := range bindings {
			if k := a.prefs.keyFor(b.id); !k.IsZero() {
				id := b.id
				ui.Shortcut(k.Mods, k.Key, func() { a.action(id) })
			}
		}
	})
}

// rekey remakes the shortcuts and the menus' key hints after the keys or
// the recording changed.
func (a *player) rekey() {
	if a.keys != nil {
		a.keys.Set(a.keyState())
	}
	a.sync()
}

// record waits for the key to bind to an action, which the panel takes
// with the focus while the window's shortcuts step aside.
func (a *player) record(id string) {
	a.keyNote = ""
	if a.recording == id {
		a.recording = ""
	} else {
		a.recording = id
		a.panel.Focus()
	}
	a.rekey()
}

// recordKey binds the key pressed while recording: Escape cancels and
// Backspace or Delete clears the action's key. Keys alone that type text
// are fine, as the player has no text to type.
func (a *player) recordKey(k ui.KeyEvent) bool {
	if a.recording == "" {
		return false
	}
	if k.Repeat {
		return true
	}
	id := a.recording
	key := ui.KeyShortcut{Mods: k.Mods & (ui.Shift | ui.Ctrl | ui.Alt | ui.Super), Key: k.Key}
	switch {
	case k.Key == ui.KeyEscape && k.Mods == 0:
		a.keyNote = ""
	case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == 0:
		a.prefs.bind(id, ui.KeyShortcut{})
		a.keyNote = labelOf(id) + " has no key now"
	case key.Accelerator() == "" || parseKey(key.Accelerator()) != key:
		// A modifier alone, or a key shortcuts cannot take: keep waiting.
		return true
	default:
		took := a.prefs.bind(id, key)
		a.keyNote = labelOf(id) + ": " + key.String()
		if took != "" {
			a.keyNote += "   (taken from " + took + ")"
		}
	}
	a.recording = ""
	a.savePrefs()
	a.rekey()
	a.panel.Repaint()
	return true
}

func labelOf(id string) string {
	for _, b := range bindings {
		if b.id == id {
			return b.label
		}
	}
	return id
}

// resetKeys gives every action its default key.
func (a *player) resetKeys() {
	a.prefs.Keys = nil
	a.recording = ""
	a.keyNote = "Keys reset to their defaults"
	a.savePrefs()
	a.rekey()
}

// The Keys tab: the bindings in two columns.
const keyRows = 12

func keyCell(w, h float32, i int) ui.Rect {
	b := settingsBox(w, h)
	col := float32(i / keyRows)
	return rect(b.X+20+col*274, settingsTop(b)+float32(i%keyRows)*27, 266, 25)
}

func keysHit(w, h, x, y float32) string {
	for i, b := range bindings {
		c := keyCell(w, h, i)
		if x >= c.X && x < c.X+c.W && y >= c.Y && y < c.Y+c.H {
			return "bind:" + b.id
		}
	}
	return ""
}

func (a *player) keysTab(p *ui.Painter, w, h float32) {
	for i, b := range bindings {
		c := keyCell(w, h, i)
		cy := c.Y + c.H/2 + 1
		recording := a.recording == b.id
		if a.hover == "bind:"+b.id || recording {
			p.Fill(c, surface, 0)
		}
		label(p, c.X+8, cy, 13, b.label, muted, false)
		key := rect(c.X+c.W-112, c.Y+2, 108, c.H-4)
		edge, text, col := muted, a.prefs.keyText(b.id), white
		if recording {
			edge, text, col = gold, "Press a key", gold
		}
		p.Border(key, edge, 1.5, 0)
		label(p, key.X+key.W/2, cy, 13, text, col, true)
	}
}

// hint is the key hint the quick menu and captions show for an action.
func (a *player) hint(id string) string {
	if k := a.prefs.keyFor(id); !k.IsZero() {
		return k.String()
	}
	return ""
}
