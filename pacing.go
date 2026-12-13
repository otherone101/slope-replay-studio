package main

import (
	"os"
	"runtime"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/egoist/mygo/ui"
)

// mygoUncapped is MyGo's pacing.Uncapped, which MYGO_UNCAPPED sets as the
// program starts: windows made while it is true present frames without
// waiting for the display (tearing allowed on Windows, display sync off
// on macOS; GTK's frame clock paces Linux regardless). MyGo is pinned to
// v1.0.0-beta.12, where it is this variable.
//
//go:linkname mygoUncapped github.com/egoist/mygo/internal/pacing.Uncapped
var mygoUncapped bool

// uncapFrames has the windows made from now present frames as soon as
// they are drawn, as the settings' playback rate above the display's asks.
func uncapFrames() {
	if !mygoUncapped && os.Getenv("MYGO_UNCAPPED") == "" {
		mygoUncapped = true
	}
}

// pace asks for playback's next frame: at the display's next refresh, or
// at the settings' cap, which the frames' deadlines keep to on average.
func (a *player) pace(p *ui.Painter) {
	limit := a.prefs.frameCap()
	if limit <= 0 {
		p.AnimationFrame()
		return
	}
	now := p.Now()
	every := time.Duration(float64(time.Second) / limit)
	if a.due.IsZero() || now.Sub(a.due) > every {
		a.due = now // late or new: start counting again
	}
	a.due = a.due.Add(every)
	p.RepaintAfter(max(0, a.due.Sub(now)))
}

// pacingNote tells, in the settings, what keeps playback from the rate
// they ask for.
func (a *player) pacingNote() string {
	switch {
	case a.win != nil && a.prefs.uncapped() != a.launchedUncapped:
		return "Restart to apply the playback rate"
	case a.prefs.uncapped() && runtime.GOOS == "linux":
		return "Linux shows the display's refresh rate at most"
	}
	return ""
}
