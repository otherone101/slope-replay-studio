package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var rates = []float64{.1, .25, .5, .75, 1, 1.5, 2, 4, 8}
var cameras = []string{"Chase", "Recorded", "Overhead"}

type result struct {
	r   *replay
	err error
}

type player struct {
	meshes                            *meshView
	marked, stats                     bool
	in, out                           float64
	hoverX                            float32
	run                               *replay
	ms                                float64
	last                              time.Time
	playing, dragging, resume, hidden bool
	rate, mode                        int
	hover, message                    string
	opening                           chan result
	// reading is game data being read, after Locate Game Data.
	reading chan meshResult
	panel   ui.Element

	// The controls fade out after a few idle seconds (active is the last
	// input) and fade is their current opacity.
	active   time.Time
	woke     bool
	fade     float32
	menuOpen bool
	// export is the clip being encoded, and saving a pending save dialog.
	export     *exportJob
	saving     chan string
	installing *ffInstall
	ffReady    bool
	// win and menu are the native window and menu bar, nil in tests.
	win  *mygo.Window
	menu map[string]*mygo.MenuItem
	// exporting marks the offscreen player an export draws frames with,
	// and gpu one whose frames the GPU draws.
	exporting, gpu bool
	// packed, for an export drawn on the GPU for ffmpeg, has its frames
	// come out as NV12.
	packed *packer

	// prefs are the settings, saved at prefsPath ("" to keep them in
	// memory), and settingsOpen shows their panel.
	prefs        settings
	prefsPath    string
	settingsOpen bool
	// tab is the settings' tab, "" for General; recording the action whose
	// key the Keys tab waits for; keyNote what the last change did; keys
	// what the window's shortcuts are made from.
	tab, recording, keyNote string
	keys                    *ui.Signal[string]
	// due is when playback's next frame is, under a frame cap, and
	// launchedUncapped whether the window presents without waiting for
	// the display.
	due              time.Time
	launchedUncapped bool
	// onGPU tells whether the scene drew on the GPU last, cost what it
	// took in milliseconds, and shown the frames a second the window shows.
	onGPU       bool
	cost, shown float64
	lastFrame   time.Time
	// frames is how many the window has presented, window how many of
	// those it drew in the last second, and recent holds their times.
	frames, window int
	recent         []time.Time
	bench          *benchStats
}

func (a *player) install(r *replay, err error) {
	if err != nil {
		a.message = err.Error()
		return
	}
	a.run = r
	a.clearLoop()
	a.ms = 0
	a.playing = false
	a.last = time.Time{}
	a.message = ""
	if a.win != nil {
		a.win.SetTitle(r.name + " — Slope Replay Studio")
	}
}

func (a *player) open() {
	a.load(func() (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Open replay", Filters: []mygo.FileFilter{{Name: "Slope replay", Extensions: []string{"rply"}}}})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	})
}

// openPath opens a replay the system or a drop handed the app.
func (a *player) openPath(path string) {
	a.load(func() (string, error) { return path, nil })
}

// load reads the replay that choose names in the background, which the
// next frame installs.
func (a *player) load(choose func() (string, error)) {
	if a.opening != nil {
		return
	}
	a.playing = false
	a.opening = make(chan result, 1)
	go func(ch chan result) {
		path, err := choose()
		var r *replay
		if err == nil && path != "" {
			r, err = load(path)
		}
		ch <- result{r, err}
	}(a.opening)
	if a.panel.Bounds().W > 0 {
		a.panel.Repaint()
	}
}

func (a *player) clearLoop() { a.marked = false; a.in = 0; a.out = 0 }
func (a *player) seek(ms float64) {
	if a.out > 0 && (ms < a.in || ms > a.out) {
		a.clearLoop()
	}
	a.ms = max(0, min(ms, a.run.end()))
	a.last = time.Time{}
	if a.ms >= a.run.end() {
		a.playing = false
	}
}

func (a *player) step(n int) {
	a.playing = false
	i := a.run.index(a.ms)
	if n < 0 && a.ms > a.run.frames[i].ms {
		i++
	}
	a.seek(a.run.frames[max(0, min(i+n, len(a.run.frames)-1))].ms)
}

func (a *player) tick(now time.Time) {
	if a.playing && !a.last.IsZero() {
		a.ms += max(0, now.Sub(a.last).Seconds()) * 1000 * rates[a.rate]
		if a.out > 0 && a.ms >= a.out {
			a.ms = a.in + math.Mod(a.ms-a.in, a.out-a.in)
		} else if a.ms >= a.run.end() {
			a.seek(a.run.end())
		}
	}
	a.last = now
}

// wake shows the controls again and restarts their idle timer, from the
// next frame's time.
func (a *player) wake() { a.woke = true; a.fade = 1 }

func (a *player) action(id string) {
	defer a.panel.Repaint()
	a.wake()
	if id != "menu" {
		a.menuOpen = false
	}
	if a.opening != nil {
		return
	}
	if a.export != nil {
		if id == "dismiss" {
			a.export.cancel()
		}
		return
	}
	a.message = ""
	if a.recording != "" && !strings.HasPrefix(id, "bind:") {
		a.recording = "" // a click elsewhere stops waiting for a key
		a.rekey()
	}
	switch {
	case strings.HasPrefix(id, "tab:"):
		a.tab = id[4:]
		a.keyNote = ""
		return
	case strings.HasPrefix(id, "bind:"):
		a.record(id[5:])
		return
	case id == "keys:reset":
		a.resetKeys()
		return
	}
	if strings.HasPrefix(id, "set:") {
		key, dir := id[4:len(id)-2], 1
		if strings.HasSuffix(id, ":-") {
			dir = -1
		}
		a.cycle(key, dir)
		return
	}
	switch id {
	case "ffmpeg":
		a.installFFmpeg()
		return
	case "panel":
		return
	case "menu":
		a.menuOpen = !a.menuOpen
		return
	case "fullscreen":
		if a.win != nil {
			a.win.ToggleFullScreen()
		}
		return
	case "open", "help", "export", "settings":
		a.stats = false
	}
	switch id {
	case "settings":
		a.settingsOpen = !a.settingsOpen
		a.ffReady = privateFFmpeg() != "" && ffmpegPath() == privateFFmpeg()
		a.keyNote = ""
		return
	case "help":
		// The shortcuts are the settings' Keys tab.
		a.settingsOpen = !a.settingsOpen || a.tab != "keys"
		a.tab, a.keyNote = "keys", ""
		return
	case "dismiss":
		if !a.settingsOpen && !a.stats && a.win != nil && a.win.IsFullScreen() {
			a.win.SetFullScreen(false)
		}
	}
	a.settingsOpen = false
	switch id {
	case "open":
		a.open()
		return
	case "gamedata":
		a.locateGameData()
		return
	case "stats":
		a.stats = !a.stats
		a.sync()
		return
	case "dismiss":
		a.stats = false
	}
	if a.run == nil {
		return
	}
	switch id {
	case "in":
		a.marked = true
		a.in = a.ms
		a.out = 0
	case "out":
		if !a.marked || a.ms <= a.in {
			a.message = fmt.Sprintf("Press %s at the start of the clip, then %s at a later time.", a.prefs.keyText("in"), a.prefs.keyText("out"))
		} else {
			a.out = a.ms
			a.seek(a.in)
		}
	case "clear":
		a.clearLoop()
	case "export":
		a.chooseExport()
	case "play":
		if a.ms == a.run.end() {
			a.seek(0)
		}
		a.playing = !a.playing
		a.last = time.Time{}
	case "prev":
		a.step(-1)
	case "next":
		a.step(1)
	case "back":
		a.seek(a.ms - 5000)
	case "ahead":
		a.seek(a.ms + 5000)
	case "home":
		a.seek(0)
	case "end":
		a.seek(a.run.end())
	case "faster":
		a.rate = min(len(rates)-1, a.rate+1)
	case "slower":
		a.rate = max(0, a.rate-1)
	case "reset":
		a.rate = 4
	case "view":
		a.mode = (a.mode + 1) % len(cameras)
	case "chase", "recorded", "overhead":
		a.mode = map[string]int{"chase": 0, "recorded": 1, "overhead": 2}[id]
	case "hud":
		a.hidden = !a.hidden
	}
	a.sync()
}

// sync shows the player's state in the native menu's check marks.
func (a *player) sync() {
	if a.menu == nil {
		return
	}
	for i, id := range []string{"chase", "recorded", "overhead"} {
		a.menu[id].SetChecked(a.mode == i)
	}
	a.menu["hud"].SetChecked(!a.hidden)
	a.menu["stats"].SetChecked(a.stats)
	if a.win != nil {
		a.menu["fullscreen"].SetChecked(a.win.IsFullScreen())
	}
	// The menus show the keys as bound now.
	for id, it := range a.menu {
		if id == "export2" {
			id = "export"
		}
		it.SetBadge(a.hint(id))
	}
}

func (a *player) view() {
	if !a.exporting {
		a.shortcuts()
	}
	a.panel = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(a.draw).OnPointer(a.pointer).Focusable().FocusRing(false).OnKey(a.recordKey).OnFileDrop(func(files []string) {
		for _, f := range files {
			if strings.EqualFold(filepath.Ext(f), ".rply") {
				a.wake()
				a.openPath(f)
				return
			}
		}
	}).OnHover(func(in bool) {
		if !in {
			a.hover = ""
			a.panel.Repaint()
		}
	}).OnPointerMove(func(x, y float32) {
		a.wake()
		id := a.hit(x, y)
		a.hoverX = x
		a.hover = id
		a.panel.Repaint()
	})
}

// nativeMenu builds the window's menu bar, which runs the same actions as
// the keys and the in-window quick menu.
func (a *player) nativeMenu() *mygo.Menu {
	a.menu = map[string]*mygo.MenuItem{}
	// The keys show as badges, which the window's shortcuts run, as the
	// user can bind them anew.
	item := func(id, label, _ string) *mygo.MenuItem {
		it := &mygo.MenuItem{ID: id, Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { a.action(id) }}
		a.menu[id] = it
		return it
	}
	check := func(it *mygo.MenuItem, kind mygo.MenuItemType) *mygo.MenuItem { it.Type = kind; return it }
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "File", Submenu: []*mygo.MenuItem{
			item("open", "Open Replay…", "O"),
			item("export", "Export Clip as MP4…", "E"),
			item("gamedata", "Locate Game Data…", ""),
			mygo.Separator(),
			item("settings", "Settings…", ","),
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: "Playback", Submenu: []*mygo.MenuItem{
			item("play", "Play / Pause", "Space"),
			mygo.Separator(),
			item("prev", "Previous Frame", "Left"),
			item("next", "Next Frame", "Right"),
			item("back", "Back 5 Seconds", "J"),
			item("ahead", "Forward 5 Seconds", "L"),
			item("home", "Go to Start", "Home"),
			item("end", "Go to End", "End"),
			mygo.Separator(),
			item("faster", "Faster", "Up"),
			item("slower", "Slower", "Down"),
			item("reset", "Normal Speed", "1"),
		}},
		{Label: "Clip", Submenu: []*mygo.MenuItem{
			item("in", "Set Clip In", "I"),
			item("out", "Set Clip Out", "O"),
			item("clear", "Clear Clip", "X"),
			mygo.Separator(),
			item("export2", "Export Clip as MP4…", "E"),
		}},
		{Label: "View", Submenu: []*mygo.MenuItem{
			check(item("recorded", "Recorded Camera", ""), mygo.MenuItemRadio),
			check(item("chase", "Chase Camera", ""), mygo.MenuItemRadio),
			check(item("overhead", "Overhead Camera", ""), mygo.MenuItemRadio),
			mygo.Separator(),
			check(item("hud", "Game HUD", "H"), mygo.MenuItemCheckbox),
			check(item("stats", "Run Stats", "S"), mygo.MenuItemCheckbox),
			mygo.Separator(),
			check(item("fullscreen", "Full Screen", "F11"), mygo.MenuItemCheckbox),
		}},
		{Label: "Help", Submenu: []*mygo.MenuItem{
			item("help", "Keyboard Shortcuts…", "/"),
		}},
	})
}

func main() {
	bench := flag.Duration("bench", 0, "play the replay for this long, then print how fast it drew and quit")
	shot := flag.String("shot", "", "with -bench, save the window's last frame as this PNG")
	renderer := flag.String("renderer", "", "auto, gpu or cpu, for this run only")
	fullscreen := flag.Bool("fullscreen", false, "start in full screen")
	flag.Parse()
	a := &player{rate: 4, mode: 1, prefsPath: settingsPath()}
	a.prefs = loadSettings(a.prefsPath)
	if *renderer != "" {
		a.prefs.Renderer, a.prefsPath = *renderer, "" // not saved
		a.prefs.normalize()
	}
	if a.prefs.uncapped() {
		uncapFrames()
	}
	a.launchedUncapped = a.prefs.uncapped()
	// A replay given on the command line opens at once; the system hands
	// the app the same file again through OnOpenFile, which skips it.
	var first string
	if flag.NArg() > 0 {
		first, _ = filepath.Abs(flag.Arg(0))
		a.install(load(first))
	}
	found := discoverScene(a.prefs.GameData, first)
	if found.err != nil {
		log.Print(found.err)
		if a.message == "" {
			a.message = "Could not import game data. Use File › Locate Game Data…"
		}
	} else if found.meshes != nil {
		a.useMeshes(found.meshes)
		if os.Getenv("SLOPE_PLUS_BUNDLE") == "" && found.path != a.prefs.GameData {
			a.prefs.GameData = found.path
			a.savePrefs()
		}
	}
	mygo.App.SetOpenFileExtensions("rply")
	mygo.App.OnOpenFile(func(path string) {
		if abs, _ := filepath.Abs(path); abs == first {
			first = ""
			return
		}
		if a.win != nil {
			a.win.Update(func() { a.wake(); a.openPath(path) })
		}
	})
	mygo.App.WhenReady(func() {
		title := "Slope Replay Studio"
		if a.run != nil {
			title = a.run.name + " — " + title
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: title, Width: 1200, Height: 760, MinWidth: 820, MinHeight: 500, Content: ui.View(a.view)})
		bar := a.nativeMenu()
		a.menu["export2"].Click = func(*mygo.MenuItem, *mygo.Window) { a.action("export") }
		a.win.SetMenu(bar)
		a.win.OnEnterFullScreen(a.sync)
		a.win.OnLeaveFullScreen(a.sync)
		if *fullscreen {
			a.win.SetFullScreen(true)
		}
		a.sync()
		if *bench > 0 && a.run != nil {
			go a.benchmark(*bench, *shot)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// benchmark plays the replay in the window for d, at eight times normal
// speed so it crosses more of the course, and prints what drawing the
// scene cost: the frames a second the GPU or CPU could draw it at, and
// those the window showed, which its display's refresh caps.
func (a *player) benchmark(d time.Duration, shot string) {
	a.bench = &benchStats{}
	a.win.Update(func() {
		a.seek(0)
		a.rate = len(rates) - 1
		a.playing = true
		a.panel.Repaint()
	})
	time.Sleep(d)
	done := make(chan benchStats, 1)
	a.win.Update(func() {
		done <- *a.bench
		a.bench = nil
		a.playing = false
	})
	b := <-done
	where := "CPU"
	if b.gpu {
		where = "GPU"
	}
	if b.frames > 0 {
		mean := b.total / float64(b.frames)
		fmt.Printf("renderer: %s\nframes shown: %d in %v (%.0f fps)\nscene draw: %.3f ms mean, %.3f ms worst (%.0f fps headroom)\n",
			where, b.frames, d, float64(b.frames)/d.Seconds(), mean, b.worst, 1000/max(.001, mean))
	} else {
		fmt.Println("no frames drawn")
	}
	if shot != "" {
		if png, err := a.win.CapturePage(); err != nil {
			log.Print(err)
		} else if err := os.WriteFile(shot, png, 0o644); err != nil {
			log.Print(err)
		}
	}
	mygo.App.Quit()
}

// benchStats are what a benchmark measures.
type benchStats struct {
	frames       int
	total, worst float64
	gpu          bool
}

// grouped writes n with thousands separators, for the frame count.
func grouped(n int) string {
	d := strconv.Itoa(n)
	if n < 0 {
		return d
	}
	var b strings.Builder
	for i, c := range d {
		if i > 0 && (len(d)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func stamp(ms float64) string {
	t := int(ms)
	return fmt.Sprintf("%02d:%02d.%03d", t/60000, t/1000%60, t%1000)
}

// clipName suggests a file name for an exported clip.
func clipName(run *replay, from, to float64) string {
	base := strings.TrimSuffix(run.name, filepath.Ext(run.name))
	return fmt.Sprintf("%s %s-%s.mp4", base, strings.ReplaceAll(stamp(from), ":", "."), strings.ReplaceAll(stamp(to), ":", "."))
}
