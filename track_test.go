package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDoglegUnderBall(t *testing.T) {
	r := saved(t)
	// Display frame 740 is more than 60 Z units beyond the anchor.
	// Previously the road stopped at 46 and was culled beyond 55.
	for index := 730; index <= 770; index++ {
		ball := r.frames[index].ball
		supported := false
		for _, o := range r.objects {
			if o.kind != dogleg || index < o.spawn || index >= o.stop {
				continue
			}
			road(o, func(p strip) {
				t := (ball.z - p.origin.z) / p.down.z
				if t < 0 || t > 1 {
					return
				}
				left := p.origin.add(p.down.mul(t))
				clearance := (ball.y - left.y) / math.Sqrt2
				if ball.x >= left.x && ball.x <= left.x+p.across.x && math.Abs(clearance-.5) < .015 {
					supported = true
				}
			})
		}
		if !supported {
			t.Fatalf("missing contact surface at display frame %d", index+1)
		}
	}
}

func TestDoglegVisibleAfterSeek(t *testing.T) {
	a := &player{run: saved(t), rate: 4, hidden: true}
	u := ui.NewTester(a.view, 1920, 1122)
	defer u.Close()
	a.seek(a.run.frames[739].ms)
	a.panel.Repaint()
	u.Frame()
	img := u.Image()
	// Track grid between the ball and horizon, clear of the skyline.
	rows := 0
	for y := 530; y < 670; y++ {
		greenPixels := 0
		for x := 860; x < 1060; x++ {
			if img.RGBAAt(x, y).G > 150 {
				greenPixels++
			}
		}
		if greenPixels > 130 {
			rows++
		}
	}
	if rows < 3 {
		t.Fatalf("frame 740 shows only %d transverse grid rows", rows)
	}
}

func TestRecordedMovement(t *testing.T) {
	r := saved(t)
	counts := map[int]int{}
	for _, o := range r.objects {
		if o.kind < 12 || o.kind > 15 {
			continue
		}
		counts[o.kind]++
		if len(o.motion) != min(o.stop, len(r.frames)-1)-o.spawn {
			t.Fatal("incomplete motion", o.kind, o.spawn)
		}
		if o.kind == 12 && o.spawn == 2064 && o.pos.z < 3000 {
			if math.Abs(o.position(2100, 0).x+40.224445) > .0001 {
				t.Fatal("lateral offset")
			}
		}
		if o.kind == 13 && o.spawn == 819 && o.pos.z < 1150 {
			if math.Abs(o.position(1740, 0).y+1284.3) > .1 {
				t.Fatal("vertical offset")
			}
		}
	}
	if counts[12] != 388 || counts[13]+counts[14]+counts[15] != 1125 {
		t.Fatal(counts)
	}
}
