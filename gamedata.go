package main

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// meshResult is game data read in the background, and where from.
type meshResult struct {
	path   string
	meshes *meshView
	err    error
}

// locateGameData asks for the game's data file, reads it in the
// background and, when it reads, uses it and remembers it.
func (a *player) locateGameData() {
	if a.reading != nil {
		return
	}
	a.reading = make(chan meshResult, 1)
	go func(ch chan meshResult) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Locate Slope Plus 1.3.1 game data",
			Filters: []mygo.FileFilter{{Name: "Slope Plus ZIP or WebGL data", Extensions: []string{"zip", "unityweb", "data"}}}})
		if err != nil || len(paths) == 0 {
			ch <- meshResult{err: err}
			return
		}
		m, err := readBundle(paths[0])
		ch <- meshResult{paths[0], m, err}
	}(a.reading)
}

// pollGameData takes game data read in the background.
func (a *player) pollGameData(p *ui.Painter) bool {
	if a.reading == nil {
		return false
	}
	select {
	case out := <-a.reading:
		a.reading = nil
		switch {
		case out.err != nil:
			log.Print(out.err)
			a.message = "Could not read the game data: " + firstLine(out.err.Error())
		case out.meshes != nil:
			a.useMeshes(out.meshes)
			a.prefs.GameData = out.path
			a.savePrefs()
			a.message = "Using the game data in " + filepath.Base(out.path)
		}
		a.wake()
		return false
	default:
		return true
	}
}

// useMeshes draws with the game's meshes and its HUD font from now on.
func (a *player) useMeshes(m *meshView) {
	if m == nil {
		return
	}
	if err := ui.RegisterFont(m.font, hudFont); err != nil {
		log.Print(err)
	}
	a.meshes = m
}

// firstLine is an error's first line, for the message box.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}
