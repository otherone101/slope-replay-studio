package main

import (
	"encoding/binary"
	"math"
	"os"
	"testing"
)

func saved(t testing.TB) *replay {
	t.Helper()
	r, e := load(testReplay())
	if os.IsNotExist(e) {
		t.Skip("private recording not installed")
	}
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestRecording(t *testing.T) {
	r := saved(t)
	if len(r.frames) != 30885 || r.end() != 881565 || len(r.objects) != 26057 || r.frames[30884].score != 1644 {
		t.Fatal("directory mismatch")
	}
	for i, want := range r.frames {
		if got := r.sample(want.ms); got != want {
			t.Fatal(i)
		}
	}
	a := r.sample(269834)
	if a.keys != 2 || a.score != 288 || math.Abs(a.ball.x+50.057392) > 1e-5 || math.Abs(a.speed-113.308075) > 1e-5 || a.fov != 75 || a.cam.z != 22218.09765625 {
		t.Fatal(a)
	}
	t.Log(r.peak)
}

// A tiny independent fixture keeps decoder tests active without private files.
func fixture() []byte {
	const base = 86
	const first = base + 2*28
	b := make([]byte, first+2*61)
	copy(b, []byte{4, 23, 4, 23, 4, 23})
	put := func(i, v int) { binary.LittleEndian.PutUint32(b[i:], uint32(v)) }
	put(6, 1)
	put(10, 1)
	put(14, 2)
	for i := range 2 {
		j, p := base+i*28, first+i*61
		put(j, p)
		put(j+4, i*100)
		put(j+16, int(math.Float32bits(float32(i*4))))
		put(p+12, 0x3f800000)
		put(p+29, int(math.Float32bits(60)))
		put(p+45, 0x3f800000)
		b[p+16] = byte(i)
	}
	return b
}

func TestDecode(t *testing.T) {
	b := fixture()
	r, err := decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.sample(25).ball.x != 1 || r.sample(99).keys != 0 || r.sample(100).keys != 1 {
		t.Fatal("interpolation or key timing")
	}
	for i := 0; i < len(b); i++ {
		if _, err := decode(b[:i]); err == nil {
			t.Fatalf("accepted truncated data at %d", i)
		}
	}
	for _, i := range []int{0, 6, 10, 14, 18, 86, 114, 142 + 12, 142 + 29} {
		broken := fixture()
		binary.LittleEndian.PutUint32(broken[i:], 0xffffffff)
		if _, err := decode(broken); err == nil {
			t.Errorf("accepted damaged field at %d", i)
		}
	}
}

func TestRunStats(t *testing.T) {
	r := saved(t)
	h := r.stats
	if h.score != 1644 || h.missed != 836 || h.death != 30773 || math.Abs(h.average-214.019806) > .00001 || h.peak != r.peak {
		t.Fatal(h)
	}
	for _, split := range []struct {
		score   int
		seconds float64
	}{{50, h.split50}, {100, h.split100}} {
		at := math.Round(split.seconds * 1000)
		if r.telemetry(at).score != split.score || r.telemetry(at-1).score != split.score-1 {
			t.Fatal(split)
		}
	}
	at := r.telemetry(19725)
	if at.frameNumber != 740 || at.score != 6 || at.missed != 0 || math.Abs(at.velocity-47.4549942) > .00001 {
		t.Fatal(at)
	}
	if m := r.telemetry(124657); m.score != 91 || m.missed != 4 || m.velocity != r.frames[4623].speed {
		t.Fatal(m)
	}
	if m := r.telemetry(r.frames[3937].ms); m.missed != 1 || m.score != 70 {
		t.Fatal(m)
	}
	end := r.telemetry(r.end())
	if end.runMS != 878516 || end.score != h.score || end.missed != h.missed {
		t.Fatal(end)
	}
}
