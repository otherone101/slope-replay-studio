package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Exercise the native renderer entirely in memory, including the post-run fall.
func TestNativeFrames(t *testing.T) {
	a := &player{run: saved(t), rate: 4}
	u := ui.NewTester(a.view, 1100, 700)
	defer u.Close()
	for _, shot := range []struct {
		ms   float64
		mode int
	}{{0, 0}, {8100, 0}, {269834, 1}, {600000, 2}, {880000, 0}} {
		a.seek(shot.ms)
		a.mode = shot.mode
		a.panel.Repaint()
		u.Frame()
		img := u.Image()
		bright := 0
		for y := 180; y < 560; y++ {
			for x := 350; x < 750; x++ {
				c := img.RGBAAt(x, y)
				if c.G > 180 && c.R < 150 && c.B < 160 {
					bright++
				}
			}
		}
		if bright < 50 {
			t.Fatalf("no bright green scene at %+v", shot)
		}
	}
}

// Check the scene without HUD text or transport controls contributing
// to the pixel counts at the review timestamp.
func TestWireframeScene(t *testing.T) {
	a := &player{run: saved(t), rate: 4, hidden: true, ms: 124657}
	u := ui.NewTester(a.view, 1188, 764)
	defer u.Close()
	u.Frame()
	img := u.Image()
	var sky, towers, rails, markings int
	for y := 60; y < 640; y++ {
		for x := 0; x < 1188; x++ {
			c := img.RGBAAt(x, y)
			switch {
			case c.R == 0 && c.G == 0 && c.B == 0:
				sky++
			case c.R > 210 && c.G < 10 && c.B < 10:
				rails++
			case c.G > 170 && c.R < 10 && c.B < 10:
				if y < 300 {
					towers++
				} else {
					markings++
				}
			}
		}
	}
	if sky < 400000 || rails < 1000 || towers < 1000 || markings < 5000 {
		t.Fatalf("unexpected scene palette: black %d, rail %d, tower %d, track %d", sky, rails, towers, markings)
	}
}
