package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// settings are the player's preferences, kept as JSON in the user's
// configuration directory. Each is one of its option's values.
type settings struct {
	Renderer   string `json:"renderer"`
	Playback   string `json:"playbackRate"`
	FrameTime  string `json:"frameTime"`
	HideAfter  string `json:"hideControlsAfter"`
	Resolution string `json:"exportResolution"`
	FPS        string `json:"exportFPS"`
	Encoder    string `json:"exportEncoder"`
	Quality    string `json:"exportQuality"`
	ExportHUD  string `json:"exportHUD"`
	// Keys are the keys the user bound differently from the defaults, as
	// accelerators by action, "" for none.
	Keys map[string]string `json:"keys,omitempty"`
	// GameData is the game's data file, chosen with Locate Game Data.
	GameData string `json:"gameData,omitempty"`
}

// option is a setting the settings panel cycles through.
type option struct {
	key, label, def string
	values, names   []string
}

var options = []option{
	{"renderer", "Renderer", "auto", []string{"auto", "gpu", "cpu"}, []string{"Auto", "GPU", "CPU"}},
	{"playback", "Playback rate", "display", []string{"display", "144", "240", "360", "500", "unlimited"},
		[]string{"Display refresh", "Up to 144 fps", "Up to 240 fps", "Up to 360 fps", "Up to 500 fps", "Unlimited"}},
	{"frameTime", "Frame time", "off", []string{"off", "on"}, []string{"Hidden", "Shown"}},
	{"hideAfter", "Hide controls", "3", []string{"3", "5", "10", "never"}, []string{"After 3 s", "After 5 s", "After 10 s", "Never"}},
	{"resolution", "Export size", "1080", []string{"720", "1080", "1440", "2160"}, []string{"1280×720", "1920×1080", "2560×1440", "3840×2160"}},
	{"fps", "Export rate", "60", []string{"30", "60", "120", "144", "240"}, []string{"30 fps", "60 fps", "120 fps", "144 fps", "240 fps"}},
	{"encoder", "Encoder", "auto", []string{"auto", "x264", "system"}, []string{"GPU first", "x264 (CPU)", "System"}},
	{"quality", "Quality", "high", []string{"standard", "high", "max"}, []string{"Standard", "High", "Maximum"}},
	{"exportHUD", "Export HUD", "on", []string{"on", "off"}, []string{"Shown", "Hidden"}},
}

// field returns the setting an option sets.
func (c *settings) field(key string) *string {
	switch key {
	case "renderer":
		return &c.Renderer
	case "playback":
		return &c.Playback
	case "frameTime":
		return &c.FrameTime
	case "hideAfter":
		return &c.HideAfter
	case "resolution":
		return &c.Resolution
	case "fps":
		return &c.FPS
	case "encoder":
		return &c.Encoder
	case "quality":
		return &c.Quality
	case "exportHUD":
		return &c.ExportHUD
	}
	return nil
}

// normalize sets each setting that is not one of its values to its
// default.
func (c *settings) normalize() {
	for _, o := range options {
		if v := c.field(o.key); !slices.Contains(o.values, *v) {
			*v = o.def
		}
	}
}

func defaultSettings() settings {
	var c settings
	c.normalize()
	return c
}

// settingsPath returns where the settings live, "" where there is no
// configuration directory.
func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "slope-replay-studio", "settings.json")
}

func loadSettings(path string) settings {
	c := defaultSettings()
	if path == "" {
		return c
	}
	if data, err := os.ReadFile(path); err == nil {
		var read settings
		if json.Unmarshal(data, &read) == nil {
			// Settings the file leaves out keep their defaults.
			for _, o := range options {
				if v := *read.field(o.key); slices.Contains(o.values, v) {
					*c.field(o.key) = v
				}
			}
			c.Keys = cleanKeys(read.Keys)
			c.GameData = read.GameData
		}
	}
	return c
}

func (c settings) save(path string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// hideAfter is how long the controls stay after the last input, 0 for
// always.
func (c settings) hideAfter() time.Duration {
	n, err := strconv.Atoi(c.HideAfter)
	if err != nil {
		return 0
	}
	return time.Duration(n) * time.Second
}

// uncapped tells whether playback asks for more frames than the display
// shows, which frames presenting without waiting for it give.
func (c settings) uncapped() bool { return c.Playback != "display" }

// frameCap is the most frames a second playback draws, 0 for no limit
// but the display's.
func (c settings) frameCap() float64 {
	n, _ := strconv.Atoi(c.Playback)
	return float64(n)
}

// exportSize returns the export's size and frame rate.
func (c settings) exportSize() (w, h, fps int) {
	h, _ = strconv.Atoi(c.Resolution)
	fps, _ = strconv.Atoi(c.FPS)
	return h * 16 / 9, h, fps
}

// bitsPerPixel is the encoders' bitrate for each quality, per pixel and
// frame, and crf x264's constant rate factor.
func (c settings) bitsPerPixel() (bpp float64, crf int) {
	switch c.Quality {
	case "standard":
		return .08, 23
	case "max":
		return .25, 14
	}
	return .14, 18
}

// cycle moves an option to its next value, or its last for dir < 0.
func (a *player) cycle(key string, dir int) {
	for _, o := range options {
		if o.key != key {
			continue
		}
		v := a.prefs.field(key)
		i := slices.Index(o.values, *v)
		*v = o.values[(i+dir+len(o.values))%len(o.values)]
	}
	a.savePrefs()
	a.sync()
}

func (a *player) savePrefs() {
	if err := a.prefs.save(a.prefsPath); err != nil {
		a.message = "Could not save settings: " + err.Error()
	}
}

// The settings panel's layout: a title, the General and Keys tabs, and
// the tab's rows, an option a row on General and two columns of keys.
func settingsBox(w, h float32) ui.Rect {
	const height = 480
	return rect(w/2-290, max(10, h/2-height/2-20), 580, height)
}

// settingsTop is where the tab's rows start.
func settingsTop(b ui.Rect) float32 { return b.Y + 92 }

func settingsRow(w, h float32, i int) ui.Rect {
	b := settingsBox(w, h)
	return rect(b.X+20, settingsTop(b)+float32(i)*36, b.W-40, 34)
}

var settingsTabs = [][2]string{{"general", "General"}, {"keys", "Keys"}}

func settingsTab(w, h float32, i int) ui.Rect {
	b := settingsBox(w, h)
	return rect(b.X+20+float32(i)*130, b.Y+50, 122, 30)
}

func ffButton(w, h float32) ui.Rect {
	b := settingsBox(w, h)
	return rect(b.X+b.W-222, b.Y+50, 202, 30)
}

func resetKeysButton(w, h float32) ui.Rect {
	b := settingsBox(w, h)
	return rect(b.X+b.W-170, b.Y+50, 150, 30)
}

// settingsHit returns what the panel has at (x, y): "tab:name" for a tab,
// "set:key:+" or "set:key:-" for an option's arrows or value, "bind:id"
// for an action's key, "keys:reset", and "panel" elsewhere inside.
func (a *player) settingsHit(w, h, x, y float32) string {
	b := settingsBox(w, h)
	inside := func(v ui.Rect) bool { return x >= v.X && x < v.X+v.W && y >= v.Y && y < v.Y+v.H }
	if !inside(b) {
		return ""
	}
	for i, tab := range settingsTabs {
		if inside(settingsTab(w, h, i)) {
			return "tab:" + tab[0]
		}
	}
	if a.tab == "keys" {
		if inside(resetKeysButton(w, h)) {
			return "keys:reset"
		}
		if id := keysHit(w, h, x, y); id != "" {
			return id
		}
		return "panel"
	}
	if currentBuild.size > 0 && inside(ffButton(w, h)) {
		return "ffmpeg"
	}
	for i, o := range options {
		row := settingsRow(w, h, i)
		if y < row.Y || y >= row.Y+row.H {
			continue
		}
		switch {
		case x >= row.X+row.W-300 && x < row.X+row.W-260:
			return "set:" + o.key + ":-"
		case x >= row.X+row.W-260:
			return "set:" + o.key + ":+"
		}
	}
	return "panel"
}

func (a *player) settingsPanel(p *ui.Painter, w, h float32) {
	b := settingsBox(w, h)
	p.Fill(b, s.RGBA(0, 0, 0, .94), 0)
	p.Border(b, white, 2, 0)
	label(p, b.X+b.W/2, b.Y+26, 20, "Settings", white, true)
	for i, tab := range settingsTabs {
		r := settingsTab(w, h, i)
		on := a.tab == tab[0] || a.tab == "" && i == 0
		edge, col := muted, muted
		if on {
			p.Fill(r, surface, 0)
			edge, col = white, white
		} else if a.hover == "tab:"+tab[0] {
			col = white
		}
		p.Border(r, edge, 2, 0)
		label(p, r.X+r.W/2, r.Y+r.H/2+1, 14, tab[1], col, true)
	}
	if a.tab == "keys" {
		r := resetKeysButton(w, h)
		col := muted
		if a.hover == "keys:reset" {
			p.Fill(r, surface, 0)
			col = white
		}
		p.Border(r, muted, 2, 0)
		label(p, r.X+r.W/2, r.Y+r.H/2+1, 13, "Reset to defaults", col, true)
		a.keysTab(p, w, h)
		note := a.keyNote
		if note == "" {
			note = "Click an action, then press its new key"
		}
		label(p, b.X+b.W/2, b.Y+b.H-48, 13, note, muted, true)
		hint := "Esc  Close"
		if a.recording != "" {
			hint = "Esc  Cancel   ·   Backspace  No key"
		}
		label(p, b.X+b.W/2, b.Y+b.H-24, 13, hint, muted, true)
		return
	}
	if currentBuild.size > 0 {
		r := ffButton(w, h)
		text := fmt.Sprintf("Install FFmpeg · %d MB", (currentBuild.size+999999)/1000000)
		if j := a.installing; j != nil {
			text = fmt.Sprintf("Cancel · %d%%", j.downloaded.Load()*100/currentBuild.size)
			if j.downloaded.Load() >= currentBuild.size {
				text = "Unpacking · Cancel"
			}
		} else if a.ffReady {
			text = "FFmpeg installed"
		}
		if a.hover == "ffmpeg" {
			p.Fill(r, surface, 0)
		}
		p.Border(r, green, 2, 0)
		label(p, r.X+r.W/2, r.Y+r.H/2+1, 13, text, white, true)
	}
	for i, o := range options {
		row := settingsRow(w, h, i)
		cy := row.Y + row.H/2 + 1
		hovered := len(a.hover) > 4 && a.hover[:4] == "set:" && a.hover[4:len(a.hover)-2] == o.key
		if hovered {
			p.Fill(row, surface, 0)
		}
		label(p, row.X+14, cy, 15, o.label, muted, false)
		v := *a.prefs.field(o.key)
		name := o.names[slices.Index(o.values, v)]
		left := rect(row.X+row.W-296, row.Y+4, 32, row.H-8)
		right := rect(row.X+row.W-44, row.Y+4, 32, row.H-8)
		for _, arrow := range []struct {
			r    ui.Rect
			text string
		}{{left, "<"}, {right, ">"}} {
			p.Border(arrow.r, muted, 2, 0)
			label(p, arrow.r.X+arrow.r.W/2, cy, 15, arrow.text, white, true)
		}
		label(p, row.X+row.W-154, cy, 15, name, white, true)
	}
	status := "Drawing on the CPU"
	switch {
	case a.meshes == nil:
		status = "No game data: drawing the outline view (File › Locate Game Data…)"
	case a.onGPU:
		status = "Drawing on the GPU"
	case a.prefs.Renderer == "gpu":
		status = "No GPU renderer in this window: drawing on the CPU"
	}
	if note := a.pacingNote(); note != "" {
		status += "   ·   " + note
	} else if name := encoderName(); name != "" {
		status += "   ·   Encoder " + name
	}
	label(p, b.X+b.W/2, b.Y+b.H-48, 13, status, muted, true)
	label(p, b.X+b.W/2, b.Y+b.H-24, 13, "Click a value to change it   ·   Esc  Close", muted, true)
}

// frameNote tells how many frames the window has presented in the last
// second and since it opened.
func (a *player) frameNote() string {
	return fmt.Sprintf("%s in the last second   ·   %s drawn", grouped(a.window), grouped(a.frames))
}

// frameTime shows what drawing the scene costs, how many frames a second
// the window shows, and how many it has presented in the last second and
// since it opened.
func (a *player) frameTime(p *ui.Painter, w, h float32) {
	where := "CPU"
	if a.onGPU {
		where = "GPU"
	}
	text := fmt.Sprintf("%s  %.2f ms a frame  (%.0f fps headroom)", where, a.cost, 1000/max(.01, a.cost))
	if a.shown > 0 {
		text += fmt.Sprintf("   ·   %.0f fps shown", a.shown)
	}
	// Keep the readout below the telemetry and clear of the centered score.
	k := min(w/600, h/700)
	x, y := 10*k, 130*k
	if a.hidden {
		y = x
	}
	style := s.Of(s.FontSize(13))
	timing := p.ShapeText(text, style, 0)
	counts := p.ShapeText(a.frameNote(), style, 0)
	box := rect(x, y, max(timing.Width, counts.Width)+16, timing.Height+counts.Height+12)
	p.Fill(box, s.RGBA(0, 0, 0, .7), 0)
	p.Text(timing, x+8, y+5, white)
	p.Text(counts, x+8, y+7+timing.Height, white)

	// Expiring each draw individually would replace it with another draw
	// and repeat the entire burst every second. Sample once per idle second.
	if !a.playing {
		p.RepaintAfter(time.Second + time.Millisecond)
	}
}
