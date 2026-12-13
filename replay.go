package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
)

type vec struct{ x, y, z float64 }

func (a vec) add(b vec) vec     { return vec{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec) sub(b vec) vec     { return a.add(b.mul(-1)) }
func (a vec) mul(t float64) vec { return vec{a.x * t, a.y * t, a.z * t} }
func (a vec) dot(b vec) float64 { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec) cross(b vec) vec   { return vec{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x} }

type quat struct {
	v vec
	w float64
}

func (q quat) rotate(a vec) vec { t := q.v.cross(a).mul(2); return a.add(t.mul(q.w)).add(q.v.cross(t)) }
func (q quat) mix(b quat, t float64) quat {
	if q.v.dot(b.v)+q.w*b.w < 0 {
		b = quat{b.v.mul(-1), -b.w}
	}
	v, w := q.v.mul(1-t).add(b.v.mul(t)), q.w*(1-t)+b.w*t
	k := 1 / math.Sqrt(v.dot(v)+w*w)
	return quat{v.mul(k), w * k}
}

type frame struct {
	ms, speed, fov float64
	ball, cam      vec
	spin, look     quat
	keys           byte
	score, missed  int
}

type object struct {
	pos         vec
	kind        int
	spawn, stop int // zero-based, exclusive stop
	groupMotion [][3]float32
	motion      []float32 // X for lateral movers, Y for vertical movers
}

type summary struct {
	score, missed                    int
	peak, average, split50, split100 float64
	death                            int
}

type roadHeight struct{ along, height float64 }

type replay struct {
	buildings   []object
	profile     []roadHeight
	stats       summary
	backgroundX []float32
	name        string
	frames      []frame
	objects     []object
	peak        float64
	firstSpawn  int
}

func (r *replay) end() float64 { return r.frames[len(r.frames)-1].ms }
func (r *replay) index(ms float64) int {
	return max(0, sort.Search(len(r.frames), func(i int) bool { return r.frames[i].ms > ms })-1)
}

func (r *replay) sample(ms float64) frame {
	i := r.index(ms)
	a := r.frames[i]
	if ms <= a.ms || i == len(r.frames)-1 {
		return a
	}
	b := r.frames[i+1]
	t := (ms - a.ms) / (b.ms - a.ms)
	a.ms = ms
	a.ball = a.ball.add(b.ball.sub(a.ball).mul(t))
	a.cam = a.cam.add(b.cam.sub(a.cam).mul(t))
	a.spin = a.spin.mix(b.spin, t)
	a.look = a.look.mix(b.look, t)
	a.speed += (b.speed - a.speed) * t
	a.fov += (b.fov - a.fov) * t
	return a
}

func load(path string) (*replay, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 128 << 20
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("Expected a replay file up to 128 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	r, err := decode(data)
	if err != nil {
		return nil, err
	}
	r.name = filepath.Base(path)
	return r, nil
}

func decode(b []byte) (*replay, error) {
	u := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	f := func(i int) float64 { return float64(math.Float32frombits(uint32(u(i)))) }
	v := func(i int) vec { return vec{f(i), f(i + 4), f(i + 8)} }
	q := func(i int) quat { return quat{v(i), f(i + 12)} }
	if len(b) < 85 || !bytes.Equal(b[:6], []byte{4, 23, 4, 23, 4, 23}) || u(6) != 1 {
		return nil, errors.New("Unsupported replay signature or version")
	}
	// Variable metadata, frame directory, section indices, then 24-byte scene entries.
	start, n := 85+u(10), u(14)
	scene := start + 28*n + 4*u(18)
	if n < 2 || n > 1000000 || scene > len(b) {
		return nil, errors.New("Invalid replay directory")
	}
	first := u(start)
	if first < scene || first > len(b)-61*n || (first-scene)%24 != 0 {
		return nil, errors.New("Invalid scene table")
	}
	r := &replay{frames: make([]frame, n), firstSpawn: n - 1}
	r.stats = summary{score: u(43), death: u(47), peak: f(55), average: f(59), split50: f(63), split100: f(67), missed: u(71)}
	if r.stats.death <= 0 || r.stats.death >= n {
		r.stats.death = n - 1
	}
	for i := scene; i < first; i += 24 {
		pos := v(i + 8)
		if !(pos.dot(pos) < 1e16) {
			return nil, errors.New("Invalid object coordinates")
		}
		spawn, stop := u(i), u(i+4)
		if stop == math.MaxUint32 {
			stop = n
		}
		if spawn >= n || stop > n || stop <= spawn {
			return nil, errors.New("Invalid object lifetime")
		}
		r.firstSpawn = min(r.firstSpawn, spawn)
		r.objects = append(r.objects, object{pos: pos, kind: u(i + 20), spawn: spawn, stop: stop})
	}
	cursor := make([]int, n)
	prev := first - 61
	for i := range r.frames {
		j := start + i*28
		p := u(j)
		if p < prev+61 || p > len(b)-61 || u(j+8) != 0 {
			return nil, fmt.Errorf("Invalid frame offset or time at %d", i+1)
		}
		prev = p
		cursor[i] = p + 61
		a := frame{ms: float64(u(j + 4)), ball: v(j + 16), spin: q(p), keys: b[p+16], cam: v(p + 17), fov: f(p + 29), look: q(p + 33), speed: f(p + 49), score: u(p + 53), missed: u(p + 57)}
		if (i == 0 && a.ms != 0) || (i > 0 && a.ms <= r.frames[i-1].ms) || !(math.Abs(a.speed) < 1e6 && a.fov > 1 && a.fov < 175 && a.ball.dot(a.ball)+a.cam.dot(a.cam) < 1e16) {
			return nil, fmt.Errorf("Invalid sample at frame %d", i+1)
		}
		for _, rot := range []quat{a.spin, a.look} {
			if !(math.Abs(rot.v.dot(rot.v)+rot.w*rot.w-1) < .01) {
				return nil, fmt.Errorf("Invalid rotation at frame %d", i+1)
			}
		}
		r.frames[i] = a
		r.peak = max(r.peak, a.speed)
	}
	// The variable tail is packed in object-table order. Resolve before
	// sorting by depth. The terminal sample has no tail.
	for k := range r.objects {
		o := &r.objects[k]
		stride := 4
		switch o.kind {
		case 0:
			stride = 12 // moving background groups store all three axes
		case 12, 13, 14, 15:
		default:
			continue
		}
		for i := o.spawn; i < min(o.stop, n-1); i++ {
			p := cursor[i]
			if p+stride > u(start+28*(i+1)) {
				return nil, fmt.Errorf("Missing object motion at sample %d", i+1)
			}
			cursor[i] += stride
			if o.kind == 0 {
				// Background groups share a lateral offset. Keep the last active
				// group for each timestamp rather than snapping to the next road tile.
				if len(r.backgroundX) == 0 {
					r.backgroundX = make([]float32, n)
				}
				xyz := v(p)
				if !(xyz.dot(xyz) < 1e16) {
					return nil, errors.New("Invalid building position")
				}
				o.groupMotion = append(o.groupMotion, [3]float32{float32(xyz.x), float32(xyz.y), float32(xyz.z)})
				r.backgroundX[i] = float32(xyz.x)
			} else {
				value := f(p)
				if !(math.Abs(value) < 1e8) {
					return nil, errors.New("Invalid moving obstacle coordinate")
				}
				o.motion = append(o.motion, float32(value))
			}
		}
	}
	if len(r.backgroundX) > 1 {
		r.backgroundX[n-1] = r.backgroundX[n-2]
	}
	// Track anchors supply a stable elevation for the skyline, even while
	// the recorded ball is airborne or has fallen off the course.
	for _, o := range r.objects {
		if o.kind == 0 {
			r.buildings = append(r.buildings, o)
		}
		switch o.kind {
		case dogleg, thin, slope, speedTile, jump, splitJump, bankLeft, bankRight:
			r.profile = append(r.profile, roadHeight{(o.pos.z - o.pos.y) / math.Sqrt2, (o.pos.z + o.pos.y) / math.Sqrt2})
		}
	}
	sort.Slice(r.profile, func(i, j int) bool { return r.profile[i].along < r.profile[j].along })
	sort.SliceStable(r.objects, func(i, j int) bool { return r.objects[i].pos.z < r.objects[j].pos.z })
	return r, nil
}

func (o object) position(index int, t float64) vec {
	p := o.pos
	if n := len(o.groupMotion); n > 0 {
		i := min(n-1, max(0, index-o.spawn))
		point := func(j int) vec { v := o.groupMotion[j]; return vec{float64(v[0]), float64(v[1]), float64(v[2])} }
		a, b := point(i), point(min(i+1, n-1))
		return a.add(b.sub(a).mul(t))
	}
	if len(o.motion) == 0 {
		return p
	}
	i := min(len(o.motion)-1, max(0, index-o.spawn))
	a, b := float64(o.motion[i]), float64(o.motion[min(i+1, len(o.motion)-1)])
	val := a + (b-a)*t
	if o.kind == 12 {
		p.x = val
	} else {
		p.y = val
	}
	return p
}

// Slope Plus renders the score and velocity from f0, and missed points
// from f1. The run timer freezes at death while the replay keeps playing.
type telemetry struct {
	frameNumber, score, missed int
	velocity, runMS            float64
}

func (r *replay) telemetry(ms float64) telemetry {
	i := r.index(ms)
	f := r.frames[i]
	return telemetry{i + 1, f.score, r.frames[min(i+1, len(r.frames)-1)].missed, f.speed, min(ms, r.frames[r.stats.death].ms)}
}

func (r *replay) elevation(at float64) float64 {
	p := r.profile
	if len(p) == 0 {
		return 0
	}
	i := sort.Search(len(p), func(i int) bool { return p[i].along >= at })
	if i == 0 {
		return p[0].height
	}
	if i == len(p) {
		return p[i-1].height
	}
	a, b := p[i-1], p[i]
	return a.height + (b.height-a.height)*(at-a.along)/(b.along-a.along)
}
