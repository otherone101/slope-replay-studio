package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The game's palette: green on black, as its menus and game over screen.
var (
	ink     = s.RGB(0, 0, 0)
	white   = s.RGB(0, 255, 0)
	muted   = s.RGB(0, 150, 0)
	surface = s.RGB(0, 40, 0)
	gold    = s.Hex("#f9c664")
)

// The controls fade out over idleFade once they have stayed the time the
// settings give after the last input.
const idleFade = 400 * time.Millisecond

func rect(x, y, w, h float32) ui.Rect { return ui.Rect{X: x, Y: y, W: w, H: h} }
func label(p *ui.Painter, x, y, size float32, str string, col s.Color, center bool) {
	gameText(p, x, y, size, str, col, center)
}

type button struct {
	id, text string
	r        ui.Rect
}

func (a *player) buttons(w, h float32) []button {
	m, y := w/2, h-38
	list := []button{
		{"menu", "Menu", rect(w-104, 14, 90, 32)},
		{"home", "Start", rect(m-194, y-17, 50, 34)},
		{"back", "−5 s", rect(m-138, y-17, 50, 34)},
		{"prev", "prev", rect(m-82, y-17, 44, 34)},
		{"play", "play", rect(m-24, y-24, 48, 48)},
		{"next", "next", rect(m+38, y-17, 44, 34)},
		{"ahead", "+5 s", rect(m+88, y-17, 50, 34)},
		{"end", "End", rect(m+144, y-17, 50, 34)},
		{"slower", "−", rect(w-174, y-17, 34, 34)},
		{"reset", fmt.Sprintf("%g×", rates[a.rate]), rect(w-136, y-17, 76, 34)},
		{"faster", "+", rect(w-56, y-17, 34, 34)},
	}
	// Clip buttons sit between the transport and the speed when there is room.
	if w >= 1160 {
		list = append(list, button{"in", "In", rect(w-374, y-17, 40, 34)}, button{"out", "Out", rect(w-328, y-17, 40, 34)},
			button{"export", "Export", rect(w-282, y-17, 96, 34)})
	}
	return list
}

// quickItems are the rows of the in-window quick menu.
func (a *player) quickItems() [][3]string {
	hud := "On"
	if a.hidden {
		hud = "Off"
	}
	items := [][3]string{
		{"open", "Open Replay"},
		{"export", "Export Clip"},
		{"view", "Camera: " + cameras[a.mode]},
		{"hud", "Game HUD: " + hud},
		{"stats", "Run Stats"},
		{"fullscreen", "Full Screen"},
		{"gamedata", "Locate Game Data"},
		{"settings", "Settings"},
		{"help", "Keyboard Shortcuts"},
	}
	for i := range items {
		items[i][2] = a.hint(items[i][0])
	}
	return items
}

func quickRow(w float32, i int) ui.Rect { return rect(w-274, 54+float32(i)*34, 260, 34) }

func (a *player) hit(x, y float32) string {
	r := a.panel.Bounds()
	inside := func(v ui.Rect) bool { return x >= v.X && x < v.X+v.W && y >= v.Y && y < v.Y+v.H }
	if a.settingsOpen {
		if id := a.settingsHit(r.W, r.H, x, y); id != "" {
			return id
		}
	}
	if a.menuOpen {
		for i, it := range a.quickItems() {
			if inside(quickRow(r.W, i)) {
				return "quick:" + it[0]
			}
		}
	}
	if y >= r.H-118 && y <= r.H-70 && a.run != nil {
		return "seek"
	}
	for _, b := range a.buttons(r.W, r.H) {
		if inside(b.r) {
			return b.id
		}
	}
	return ""
}

func (a *player) pointer(e ui.PointerEvent) {
	a.wake()
	if e.Button != 0 || a.opening != nil {
		return
	}
	if e.Kind == ui.PointerPress {
		id := a.hit(e.X, e.Y)
		if len(id) > 6 && id[:6] == "quick:" {
			a.action(id[6:])
			return
		}
		if id != "seek" || a.export != nil || a.settingsOpen {
			switch {
			case id == "" && a.menuOpen:
				id = "menu"
			case a.settingsOpen && (id == "" || id == "seek"):
				id = "settings" // a click outside closes the panel
			}
			if id != "" {
				a.action(id)
			}
			return
		}
		a.menuOpen = false
		a.dragging = true
		a.resume = a.playing
		a.playing = false
	}
	if a.dragging {
		if e.Kind != ui.PointerCancel {
			a.seek(float64((e.X-24)/(a.panel.Bounds().W-48)) * a.run.end())
		}
		if e.Kind == ui.PointerRelease || e.Kind == ui.PointerCancel {
			a.dragging = false
			a.playing = a.resume && a.ms < a.run.end()
		}
		a.panel.Repaint()
	}
}

// poll collects what background work finished since the last frame.
func (a *player) poll(p *ui.Painter) {
	if j := a.installing; j != nil {
		select {
		case err := <-j.done:
			a.installing = nil
			switch {
			case err == nil:
				a.ffReady = true
				a.message = "FFmpeg installed. Ready to export."
			case errors.Is(err, context.Canceled):
				a.message = "FFmpeg installation cancelled."
			default:
				a.message = "FFmpeg install failed. Check your connection and disk space."
				fmt.Println(err)
			}
		default:
			p.RepaintAfter(100 * time.Millisecond)
		}
	}
	if a.opening != nil {
		select {
		case out := <-a.opening:
			a.opening = nil
			if out.err != nil || out.r != nil {
				a.install(out.r, out.err)
				a.sync()
			}
		default:
			p.RepaintAfter(50 * time.Millisecond)
		}
	}
	if a.pollGameData(p) {
		p.RepaintAfter(100 * time.Millisecond)
	}
	if a.saving != nil {
		select {
		case path := <-a.saving:
			a.saving = nil
			if path != "" {
				a.startExport(path)
			}
		default:
			p.RepaintAfter(50 * time.Millisecond)
		}
	}
	if a.export != nil {
		select {
		case err := <-a.export.finished:
			switch {
			case errors.Is(err, errCancelled):
				a.message = "Export cancelled."
			case err != nil:
				a.message = "Export failed: " + err.Error()
			default:
				a.message = "Saved " + filepath.Base(a.export.path)
			}
			a.export = nil
			a.wake()
		default:
			p.RepaintAfter(100 * time.Millisecond)
		}
	}
}

// fading works out the controls' opacity, keeping them up while they are
// in use, and asks for the frames the fade needs.
func (a *player) fading(p *ui.Painter) {
	now := p.Now()
	if a.active.IsZero() || a.woke {
		a.active, a.woke = now, false
	}
	show := a.prefs.hideAfter()
	busy := a.menuOpen || a.dragging || a.stats || a.settingsOpen || a.run == nil || a.export != nil || a.saving != nil ||
		a.hover != "" || show == 0
	idle := now.Sub(a.active)
	switch {
	case busy || idle < show:
		a.fade = 1
		if !busy {
			p.RepaintAfter(show - idle + time.Millisecond)
		}
	case idle < show+idleFade:
		a.fade = 1 - float32((idle-show).Seconds()/idleFade.Seconds())
		p.AnimationFrame()
	default:
		a.fade = 0
	}
}

// faded scales a colour's opacity by the controls' fade.
func (a *player) faded(c s.Color) s.Color {
	c.A = uint8(float32(c.A) * a.fade)
	return c
}

func (a *player) draw(p *ui.Painter, r ui.Rect) {
	w, h := r.W, r.H
	if a.prefs.Renderer == "" {
		a.prefs = defaultSettings()
	}
	if a.packed != nil {
		// The frame goes out as NV12 the GPU packs (nv12Shader).
		a.packed.pack(p, func(cp *ui.Painter, v ui.Rect) {
			cp.Fill(v, ink, 0)
			a.scene(cp, v, a.run.sample(a.ms))
		})
		return
	}
	p.Fill(r, ink, 0)
	if a.exporting {
		f := a.run.sample(a.ms)
		a.scene(p, r, f)
		return
	}
	a.poll(p)
	a.fading(p)
	a.window = a.countFrame(p.Now())
	if a.run != nil {
		a.tick(p.Now())
		if a.playing {
			a.pace(p)
		}
		a.scene(p, r, a.run.sample(a.ms))
		if a.fade > 0 {
			a.controls(p, w, h)
		}
	} else {
		label(p, w/2, h/2-12, 22, "Slope Replay Studio", white, true)
		label(p, w/2, h/2+30, 15, "Drop a .rply replay here, or press "+a.prefs.keyText("open")+" to open one", white, true)
		if a.meshes == nil {
			label(p, w/2, h/2+62, 13, "Select SlopePlus1.3.1.zip with File › Locate Game Data…", muted, true)
		}
		a.drawButton(p, a.buttons(w, h)[0])
	}
	if a.run != nil && a.prefs.FrameTime == "on" {
		a.frameTime(p, w, h)
	}
	if a.menuOpen {
		a.quickMenu(p, w)
	}
	if a.settingsOpen {
		a.settingsPanel(p, w, h)
	}
	if a.stats && a.run != nil {
		a.summaryPanel(p, w, h)
	}
	if a.export != nil {
		a.exportPanel(p, w, h)
	}
	msg := a.message
	switch {
	case a.opening != nil:
		msg = "Opening replay…"
	case a.reading != nil:
		msg = "Reading game data…"
	}
	if msg != "" {
		p.Fill(rect(20, h/2-20, w-40, 40), ink, 0)
		p.Border(rect(20, h/2-20, w-40, 40), white, 2, 0)
		label(p, w/2, h/2, 14, msg, white, true)
	}
}

// countFrame records a frame the window presents at now and returns how
// many it presented in the second before it.
func (a *player) countFrame(now time.Time) int {
	a.frames++
	a.recent = append(a.recent, now)
	cut := now.Add(-time.Second)
	i := 0
	for i < len(a.recent) && !a.recent[i].After(cut) {
		i++
	}
	a.recent = a.recent[i:]
	return len(a.recent)
}

// scene draws the replay and, unless hidden, the game's HUD over it: on
// the GPU when the window draws on one (or an export renders on one) and
// the settings allow, else with the software rasterizer.
func (a *player) scene(p *ui.Painter, view ui.Rect, f frame) {
	start := time.Now()
	switch {
	case a.meshes == nil:
		a.onGPU = false
		scene(p, view, a.run, f, a.mode)
	case a.prefs.Renderer != "cpu" && (a.gpu || (!a.exporting && p.Accelerated())):
		a.onGPU = true
		a.meshes.drawGPU(p, view, a.run, f, a.mode)
	default:
		a.onGPU = false
		a.meshes.draw(p, view, a.run, f, a.mode, a.playing)
	}
	if !a.exporting {
		ms := float64(time.Since(start).Microseconds()) / 1000
		a.cost += (ms - a.cost) * .1
		if b := a.bench; b != nil && a.playing {
			b.frames++
			b.total += ms
			b.worst = max(b.worst, ms)
			b.gpu = a.onGPU
		}
		now := p.Now()
		if a.playing && !a.lastFrame.IsZero() {
			if dt := now.Sub(a.lastFrame).Seconds(); dt > 0 {
				a.shown += (1/dt - a.shown) * .1
			}
		} else if !a.playing {
			a.shown = 0
		}
		a.lastFrame = now
		if a.prefs.FrameTime == "on" && !a.playing {
			a.cost = ms
		}
	}
	if !a.hidden {
		a.hud(p, view, f)
	}
}

// controls draws the translucent transport over the bottom of the replay
// and the quick menu button, at the current fade.
func (a *player) controls(p *ui.Painter, w, h float32) {
	p.FillGradient(rect(0, h-170, w, 170), ui.LinearGradient{From: s.RGBA(0, 0, 0, 0), To: a.faded(s.RGBA(0, 0, 0, .78)), Angle: 180}, 0)
	p.FillGradient(rect(0, 0, w, 64), ui.LinearGradient{From: a.faded(s.RGBA(0, 0, 0, .45)), To: s.RGBA(0, 0, 0, 0), Angle: 180}, 0)
	a.timeline(p, w, h)
	for _, b := range a.buttons(w, h) {
		a.drawButton(p, b)
	}
}

func (a *player) quickMenu(p *ui.Painter, w float32) {
	items := a.quickItems()
	box := rect(w-276, 52, 264, float32(len(items))*34+4)
	p.Fill(box, s.RGBA(0, 0, 0, .88), 0)
	p.Border(box, white, 2, 0)
	for i, it := range items {
		row := quickRow(w, i)
		col := white
		if a.hover == "quick:"+it[0] {
			p.Fill(rect(row.X+2, row.Y+2, row.W-6, row.H-2), surface, 0)
		}
		if it[0] == "stats" && !a.stats {
			col = muted
		}
		label(p, row.X+14, row.Y+row.H/2+2, 14, it[1], col, false)
		l := p.ShapeText(it[2], s.Of(s.FontSize(13), s.Font(hudFont)), 0)
		p.Text(l, row.X+row.W-14-l.Width, row.Y+row.H/2+2-l.Height/2, muted)
	}
}

func (a *player) drawButton(p *ui.Painter, b button) {
	v := b.r
	x, y := v.X+v.W/2, v.Y+v.H/2
	bg, fg, edge := s.RGBA(0, 0, 0, .6), white, muted
	if b.id == a.hover || (b.id == "menu" && a.menuOpen) {
		bg, edge = surface, white
	}
	if b.id == "play" || b.id == "menu" {
		edge = white
	}
	if (b.id == "out" || b.id == "in") && a.marked {
		fg = gold
	}
	bg, fg, edge = a.faded(bg), a.faded(fg), a.faded(edge)
	p.Fill(v, bg, 0)
	p.Border(v, edge, 2, 0)
	switch b.id {
	case "prev", "next", "play":
		if b.id == "play" && a.playing {
			p.Fill(rect(x-7, y-9, 5, 18), fg, 0)
			p.Fill(rect(x+2, y-9, 5, 18), fg, 0)
			return
		}
		d := float32(1)
		if b.id == "prev" {
			d = -1
		}
		k := float32(7)
		if b.id == "play" {
			k = 10
		} else {
			p.Line(x+6*d, y-7, x+6*d, y+7, 2, fg)
			x -= 2 * d
		}
		var path ui.Path
		p.FillPath(path.MoveTo(x-d*k*.55, y-k).LineTo(x+d*k*.95, y).LineTo(x-d*k*.55, y+k).Close(), fg)
	default:
		label(p, x, y+1, 13, b.text, fg, true)
	}
}

func (a *player) timeline(p *ui.Painter, w, h float32) {
	r := a.run
	y := h - 80
	span := w - 48
	x := 24 + span*float32(a.ms/r.end())
	var pts [321][2]float32
	for i := range pts {
		t := float64(i) / 320
		speed := r.frames[r.index(t*r.end())].speed
		pts[i] = [2]float32{24 + span*float32(t), y - 6 - 28*float32(speed/max(1, r.peak))}
	}
	p.StrokePolyline(pts[:], 1.6, a.faded(s.RGB(0, 110, 0)))
	p.Fill(rect(24, y-2, span, 4), a.faded(surface), 0)
	p.Fill(rect(24, y-2, x-24, 4), a.faded(white), 0)
	if a.marked {
		lo := 24 + span*float32(a.in/r.end())
		mark := a.faded(gold)
		p.Line(lo, y-32, lo, y+4, 2, mark)
		hi := 24 + span
		if a.out > 0 {
			hi = 24 + span*float32(a.out/r.end())
			p.Line(hi, y-32, hi, y+4, 2, mark)
		}
		p.Fill(rect(lo, y-32, hi-lo, 34), a.faded(alpha(gold, .18)), 0)
		caption := "Clip  " + stamp(a.in) + " – end   ·   " + a.prefs.keyText("out") + "  Set out   ·   " + a.prefs.keyText("export") + "  Export"
		if a.out > 0 {
			caption = "Clip  " + stamp(a.in) + " – " + stamp(a.out) + "   ·   " + a.prefs.keyText("export") + "  Export   ·   " + a.prefs.keyText("clear") + "  Clear"
		}
		label(p, w/2, h-136, 13, caption, mark, true)
	}
	p.Line(x, y-34, x, y, 1, a.faded(white))
	p.Fill(rect(x-6, y-6, 12, 12), a.faded(white), 0)
	if a.hover == "seek" {
		hx := min(w-24, max(24, a.hoverX))
		pos := float64((hx-24)/span) * r.end()
		center := min(w-134, max(134, hx))
		p.Line(hx, y-38, hx, y+3, 1, white)
		p.Fill(rect(center-110, y-67, 220, 28), ink, 0)
		p.Border(rect(center-110, y-67, 220, 28), white, 2, 0)
		label(p, center, y-53, 12, fmt.Sprintf("%s  Score %d", stamp(pos), r.frames[r.index(pos)].score), white, true)
	}
	label(p, 24, h-48, 16, stamp(a.ms), a.faded(white), false)
	label(p, 24, h-27, 12, fmt.Sprintf("of %s  frame %d", stamp(r.end()), r.index(a.ms)+1), a.faded(muted), false)
}

func (a *player) exportPanel(p *ui.Painter, w, h float32) {
	job := a.export
	done := float32(job.done.Load()) / float32(job.frames)
	stage, renderer, enc := job.status()
	box := rect(w/2-260, h/2-74, 520, 148)
	p.Fill(box, ink, 0)
	p.Border(box, white, 2, 0)
	label(p, w/2, box.Y+28, 16, fmt.Sprintf("Exporting  %s – %s   %d×%d  %d fps", stamp(job.from), stamp(job.to), job.width, job.height, job.fps), white, true)
	p.Fill(rect(box.X+24, box.Y+52, box.W-48, 12), surface, 0)
	p.Fill(rect(box.X+24, box.Y+52, (box.W-48)*done, 12), white, 0)
	detail := stage
	if renderer != "" {
		detail += "   ·   Drawn on " + renderer
	}
	if enc != "" {
		detail += "   ·   " + enc
	}
	label(p, w/2, box.Y+90, 12, detail, muted, true)
	label(p, w/2, box.Y+118, 13, fmt.Sprintf("%d%%   ·   Esc  Cancel", int(done*100)), muted, true)
	p.RepaintAfter(100 * time.Millisecond)
}

// The game's replay overlay, laid out as its Canvas does: a 600x700
// reference resolution scaled to fit (CanvasScaler, Expand), so every
// size below is in the game's own canvas units times k.
func (a *player) hud(p *ui.Painter, v ui.Rect, f frame) {
	data := a.run.telemetry(a.ms)
	k := min(v.W/600, v.H/700)

	// Display: a vertical layout at (10, 10), 10 apart, each row 30 high,
	// behind black at 39% opacity, sized to its widest row (Missed Points).
	rows := []string{stamp(data.runMS), fmt.Sprintf("Velocity: %.2f", data.velocity), fmt.Sprintf("Missed Points: %d", data.missed)}
	x, y := v.X+10*k, v.Y+10*k
	p.Fill(rect(x, y, 359.6*k, (30*float32(len(rows))+10*float32(len(rows)-1))*k), s.RGBA(0, 0, 0, .392), 0)
	for i, row := range rows {
		gameText(p, x, y+(30*float32(i)+10*float32(i)+15)*k, 35*k, row, s.RGB(255, 255, 255), false)
	}

	// The score: a green GUIText of 80 pixels whose top centre sits at 97%
	// of the view's height.
	size := 80 * min(1, v.H/600)
	gameText(p, v.X+v.W/2, v.Y+.03*v.H+size/2, size, fmt.Sprint(data.score), green, true)

	// InputDisplay: 50-unit keys from the bottom right corner. The game's
	// InputDisplay.SetTransparency tints a released key's box and arrow
	// (0, 0.4, 0) at 150/255 opacity and a held key's pure green, opaque.
	// The arrows are best-fit Text, as large as the box allows. The keys
	// light from the recorded keys as the game's playback.renderFrame
	// does: A bit 1, D bit 2, W bit 4 and S bit 8.
	held := [4]bool{f.keys&4 != 0, f.keys&1 != 0, f.keys&8 != 0, f.keys&2 != 0}
	ox, oy := v.X+v.W-10*k, v.Y+v.H-10*k
	if !a.exporting && a.run != nil {
		// Above the transport bar while it shows, sliding back as it fades.
		oy -= 128 * a.fade
	}
	arrow := bestFit(p, "<", 50*k)
	for i, key := range []struct {
		x, y float32
		turn float32
		flip bool
	}{{-110, 60, 1, false}, {-170, 0, 0, false}, {-110, 0, -1, false}, {-50, 0, 0, true}} {
		tint := s.RGBA(0, 102, 0, 150./255)
		opaque := s.RGBA(0, 0, 0, 150./255)
		if held[i] {
			tint, opaque = s.RGB(0, 255, 0), s.RGB(0, 0, 0)
		}
		box := rect(ox+key.x*k, oy-(key.y+50)*k, 50*k, 50*k)
		p.Fill(box, opaque, 0)
		p.Border(box, tint, max(1, 2*k), 0)
		cx, cy := box.X+box.W/2, box.Y+box.H/2
		text := "<"
		if key.flip {
			text = ">"
		}
		p.Transform(ui.Rotation(key.turn*90).Around(cx, cy), func() {
			gameText(p, cx, cy, arrow, text, tint, true)
		})
	}
}

// bestFit is the largest font size at which str fits a square of side
// size, as Unity's Text best fit chooses.
func bestFit(p *ui.Painter, str string, size float32) float32 {
	l := p.ShapeText(str, s.Of(s.FontSize(100), s.Font(hudFont)), 0)
	return 100 * min(size/max(1, l.Height), size/max(1, l.Width))
}

// hudFont is the 6809 Chargen face the game's HUD uses, registered from
// the local game data at launch.
const hudFont = "6809 Chargen"

func gameText(p *ui.Painter, x, y, size float32, str string, col s.Color, center bool) {
	l := p.ShapeText(str, s.Of(s.FontSize(size), s.Font(hudFont)), 0)
	if center {
		x -= l.Width / 2
	}
	p.Text(l, x, y-l.Height/2, col)
}

func (a *player) summaryPanel(p *ui.Painter, w, h float32) {
	r := a.run
	info := r.stats
	x, y := w/2, (h-64)/2
	p.Fill(rect(x-200, y-148, 400, 296), ink, 0)
	p.Border(rect(x-200, y-148, 400, 296), white, 2, 0)
	label(p, x, y-119, 18, "Run Stats", white, true)
	split := func(seconds float64) string {
		if !(seconds > 0 && seconds < 1e7) {
			return "—"
		}
		return stamp(seconds*1000 + .5)
	}
	rows := [][2]string{
		{"Final score", fmt.Sprint(info.score)}, {"Missed points", fmt.Sprint(info.missed)},
		{"Run time", stamp(r.frames[info.death].ms)}, {"Replay duration", stamp(r.end())},
		{"Highest speed", fmt.Sprintf("%.2f", info.peak)}, {"Average speed", fmt.Sprintf("%.2f", info.average)},
		{"50 points", split(info.split50)}, {"100 points", split(info.split100)},
	}
	for i, row := range rows {
		yy := y - 80 + float32(i)*28
		label(p, x-176, yy, 14, row[0]+":", muted, false)
		label(p, x+40, yy, 14, row[1], white, false)
	}
}
