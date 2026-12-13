package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// testReplay is the recording that the tests needing one read:
// SLOPE_TEST_REPLAY, else replays/(Auto) Last Run.rply, which Git ignores.
// Their expectations are those of the run the project was developed with;
// without it they skip.
func testReplay() string {
	if path := os.Getenv("SLOPE_TEST_REPLAY"); path != "" {
		return path
	}
	return filepath.Join("replays", "(Auto) Last Run.rply")
}

// testBundle is the game data the tests read, as the app finds it:
// SLOPE_PLUS_BUNDLE, else the file the settings remember. Without one,
// the tests that need it skip.
func testBundle() string {
	if path := os.Getenv("SLOPE_PLUS_BUNDLE"); path != "" {
		return path
	}
	return loadSettings(settingsPath()).GameData
}

// TestNoReplay checks the app starts without a replay or game data, as a
// fresh install does, and opens a dropped one.
func TestNoReplay(t *testing.T) {
	a := &player{rate: 4, prefs: defaultSettings()}
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	u.Frame()
	if a.run != nil || a.message != "" || a.fade != 1 {
		t.Fatal("empty start", a.message)
	}
	u.Key(0, ui.KeySpace) // nothing to play
	path := testReplay()
	if _, err := os.Stat(path); err != nil {
		t.Skip("private recording not installed")
	}
	a.openPath(path)
	// The replay loads on another goroutine, in real time.
	for i := 0; i < 500 && a.run == nil; i++ {
		time.Sleep(10 * time.Millisecond)
		u.Advance(50 * time.Millisecond)
	}
	if a.run == nil || a.message != "" {
		t.Fatal("open", a.message)
	}
}
