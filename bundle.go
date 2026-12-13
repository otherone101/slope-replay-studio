package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed unity_reader.py
var readerSource string

const ballMesh = 41

type vertex struct {
	point vec
	u, v  float64
}
type mesh struct {
	vertices []vertex
	faces    [][3]uint32
	// The six stored mip levels of the 32x32 material texture, one color
	// channel each, from 32x32 down to 1x1.
	levels  [6][]byte
	channel int
	center  vec
	radius  float64
}

const fontRecord = 0xFFFFFFFF

// bundlePath returns the Slope Plus 1.3.1 WebGL data file to read the
// game's meshes, textures and HUD font from: SLOPE_PLUS_BUNDLE, else the
// file chosen with File › Locate Game Data…, else none.
func bundlePath(c settings) string {
	if path := os.Getenv("SLOPE_PLUS_BUNDLE"); path != "" {
		return path
	}
	return c.GameData
}

// pythonCommand returns how to run Python 3 here: python3, or on Windows,
// where it is often missing, python or the py launcher.
func pythonCommand() []string {
	for _, c := range [][]string{{"python3"}, {"python"}, {"py", "-3"}} {
		if _, err := exec.LookPath(c[0]); err == nil {
			return c
		}
	}
	return []string{"python3"}
}

func readBundle(path string) (*meshView, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	dir, err := os.UserCacheDir()
	var cache string
	if err == nil {
		key := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%s", path, info.Size(), info.ModTime().UnixNano(), readerSource)))
		cache = filepath.Join(dir, "slope-replay-studio", fmt.Sprintf("%x.gz", key))
		if data, err := cachedScene(cache); err == nil {
			if m, err := decodeScene(data); err == nil {
				return m, nil
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	python := pythonCommand()
	cmd := exec.CommandContext(ctx, python[0], append(python[1:], "-P", "-B", "-c", readerSource, path)...)
	hideWindow(cmd)
	data, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("reading Unity data: %s", e.Stderr)
		}
		return nil, err
	}
	m, err := decodeScene(data)
	if err == nil && cache != "" {
		saveScene(cache, data)
	}
	return m, err
}

func cachedScene(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	return io.ReadAll(io.LimitReader(z, 16<<20))
}

func saveScene(file string, data []byte) {
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".scene-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	_, err = z.Write(data)
	ze, fe := z.Close(), f.Close()
	if err == nil && ze == nil && fe == nil {
		_ = os.Rename(f.Name(), file)
	}
}

func decodeScene(data []byte) (*meshView, error) {
	view := new(meshView)
	stream := bytes.NewReader(data)
	read := func(x any) error { return binary.Read(stream, binary.LittleEndian, x) }
	for stream.Len() > 0 {
		var head [4]uint32
		if err := read(&head); err != nil {
			return nil, err
		}
		if head[0] == fontRecord {
			if head[1] == 0 || head[1] > 4<<20 {
				return nil, fmt.Errorf("invalid font size %d", head[1])
			}
			view.font = make([]byte, head[1])
			if err := read(view.font); err != nil {
				return nil, err
			}
			continue
		}
		id, n, nf := head[0], head[1], head[2]
		if id > ballMesh || n > 100000 || nf > 200000 || n == 0 || nf == 0 || head[3] > 1 {
			return nil, fmt.Errorf("invalid mesh header %v", head)
		}
		m := &mesh{vertices: make([]vertex, n), faces: make([][3]uint32, nf), channel: 1 - int(head[3])}
		for level := range m.levels {
			side := 32 >> level
			m.levels[level] = make([]byte, side*side)
			if err := read(m.levels[level]); err != nil {
				return nil, err
			}
		}
		for i := range m.vertices {
			var p [5]float32
			if err := read(&p); err != nil {
				return nil, err
			}
			m.vertices[i] = vertex{vec{float64(p[0]), float64(p[1]), float64(p[2])}, float64(p[3]), float64(p[4])}
		}
		if err := read(m.faces); err != nil {
			return nil, err
		}
		for _, face := range m.faces {
			if max(face[0], face[1], face[2]) >= n {
				return nil, fmt.Errorf("invalid triangle in mesh %d", id)
			}
		}
		lo, hi := m.vertices[0].point, m.vertices[0].point
		for _, v := range m.vertices {
			lo = vec{min(lo.x, v.point.x), min(lo.y, v.point.y), min(lo.z, v.point.z)}
			hi = vec{max(hi.x, v.point.x), max(hi.y, v.point.y), max(hi.z, v.point.z)}
		}
		m.center = lo.add(hi).mul(.5)
		if id == ballMesh {
			m.center = vec{} // the ball rotates about its origin
		}
		for _, v := range m.vertices {
			m.radius = max(m.radius, math.Sqrt(v.point.sub(m.center).dot(v.point.sub(m.center))))
		}
		view.models[id] = m
	}
	if view.models[ballMesh] == nil || view.models[slope] == nil || view.font == nil {
		return nil, fmt.Errorf("missing ball, slope or HUD font")
	}
	return view, nil
}
