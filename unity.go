package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/andybalholm/brotli"
	"github.com/pierrec/lz4/v4"
)

// Slope Plus 1.3.1 WebGL. Check the exact UnityWebData prefix before
// interpreting fixed offsets. Stop before the unrelated media resource.
const sceneEnd = 9343748
const sceneHash = "6bc15a7bda908950c55fb190e770df519d044a27ee513997970245c41c1267e7"

var wrongBuild = errors.New("expected the official Slope Plus 1.3.1 ZIP or WebGL data")

func importScene(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	header, err := r.Peek(16)
	if err != nil {
		return nil, wrongBuild
	}
	var src io.Reader = r
	switch {
	case string(header[:4]) == "PK\x03\x04":
		return importGameZip(f)
	case string(header) == "UnityWebData1.0\x00":
	case header[0] == 31 && header[1] == 139:
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		src = z
	default:
		src = brotli.NewReader(r)
	}
	web := make([]byte, sceneEnd)
	if _, err = io.ReadFull(src, web); err != nil || fmt.Sprintf("%x", sha256.Sum256(web)) != sceneHash {
		return nil, wrongBuild
	}
	shared, err := sharedAssets(web[8413941:])
	if err != nil {
		return nil, err
	}
	return sceneRecords(shared, web[240:3379636], nil), nil
}

// UnityFS v6 stores an LZ4 directory followed by independently compressed
// blocks. The fourth directory entry is sharedassets0.assets.
func sharedAssets(fs []byte) ([]byte, error) {
	dir := make([]byte, 1614)
	n, err := lz4.UncompressBlock(fs[50:786], dir)
	if err != nil || n != len(dir) {
		return nil, wrongBuild
	}
	const start = 0x9e5dc
	buf := make([]byte, start+16406392+131072)
	at, offset := 0, 786
	for i := 0; at < start+16406392; i++ {
		rec := dir[20+i*10:]
		size, packed := int(binary.BigEndian.Uint32(rec)), int(binary.BigEndian.Uint32(rec[4:]))
		n, err = lz4.UncompressBlock(fs[offset:offset+packed], buf[at:at+size])
		if err != nil || n != size {
			return nil, wrongBuild
		}
		at += size
		offset += packed
	}
	return buf[start : start+16406392], nil
}

// Byte ranges in the verified build. Sphere vertex and index data live
// in unity_default_resources. All material offsets refer to shared assets.
var sceneLayout = []struct {
	kind, vertices, count, indices, faces, texture int
	red                                            bool
}{
	{0, 15249460, 3460, 15239012, 1730, 4948592, false},
	{1, 15325832, 24, 15325692, 12, 9029052, true},
	{2, 15383064, 151, 15382432, 94, 15235848, false},
	{3, 15350824, 540, 15349148, 268, 15235848, false},
	{5, 15362184, 40, 15361948, 28, 15235848, false},
	{6, 15364544, 80, 15364140, 56, 15235848, false},
	{9, 15322360, 24, 15322220, 12, 4947784, true},
	{10, 15323816, 48, 15323604, 24, 4947784, true},
	{11, 15320976, 24, 15320836, 12, 4947784, true},
	{12, 15320976, 24, 15320836, 12, 4947784, true},
	{13, 15319180, 40, 15318992, 20, 4947784, true},
	{14, 15319180, 40, 15318992, 20, 4947784, true},
	{15, 15319180, 40, 15318992, 20, 4947784, true},
	{19, 15372500, 28, 15372336, 16, 15235848, false},
	{20, 15372500, 28, 15372336, 16, 15237568, false},
	{22, 15507832, 28, 15507668, 16, 15235848, false},
	{23, 15517840, 28, 15517676, 16, 15235848, false},
	{29, 15374244, 82, 15373852, 54, 15235848, false},
	{32, 15328888, 584, 15327068, 292, 4947784, true},
	{33, 15397688, 412, 15396420, 200, 15235848, false},
	{34, 15389544, 80, 15389236, 40, 4947784, true},
	{35, 15411964, 412, 15410696, 200, 15235848, false},
	{36, 15393140, 80, 15392832, 40, 4947784, true},
	{38, 15421824, 408, 15420532, 204, 15235848, false},
	{41, 282692, 515, 278016, 768, 15235848, false},
}

func sceneRecords(shared, resources []byte, windowsTextures map[int][]byte) []byte {
	var out bytes.Buffer
	put := func(x int) { var b [4]byte; binary.LittleEndian.PutUint32(b[:], uint32(x)); out.Write(b[:]) }
	for _, m := range sceneLayout {
		put(m.kind)
		put(m.count)
		put(m.faces)
		if m.red {
			put(1)
		} else {
			put(0)
		}
		if windowsTextures != nil {
			// Mesh buffers have identical contents but different base offsets.
			out.Write(windowsTextures[m.texture])
			delta := -15111248
			if m.kind == ballMesh {
				delta = 334896
			}
			m.vertices += delta
			m.indices += delta
		} else {
			writeMipChain(&out, shared[m.texture:], m.red)
		}
		data, stride, uv, scale := shared, 20, 12, 1.
		if m.kind == ballMesh {
			data, stride, uv, scale = resources, 56, 40, 6
		}
		for i := range m.count {
			v := data[m.vertices+i*stride:]
			read := func(j int) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(v[j:]))) }
			x, y, z := read(0), read(4), read(8)
			if m.kind == 0 {
				y, z = (y+z)*(math.Sqrt2/2), (z-y)*(math.Sqrt2/2)
			} else if m.kind != ballMesh {
				y, z = z, -y
			}
			for _, a := range [...]float64{x, y, z, read(uv) * scale, 1 - read(uv+4)*scale} {
				put(int(math.Float32bits(float32(a))))
			}
		}
		for i := range 3 * m.faces {
			put(int(binary.LittleEndian.Uint16(data[m.indices+i*2:])))
		}
	}
	const fontSize = 169696
	put(fontRecord)
	put(fontSize)
	put(0)
	put(0)
	fontOffset := 15690112
	if windowsTextures != nil {
		fontOffset = 583424
	}
	out.Write(shared[fontOffset : fontOffset+fontSize])
	return out.Bytes()
}

// BC1 endpoints use RGB565. Only one component is used by each material.
func writeMipChain(out *bytes.Buffer, data []byte, red bool) {
	channel := func(x uint16) int {
		if red {
			v := int(x >> 11)
			return v<<3 | v>>2
		}
		v := int(x >> 5 & 63)
		return v<<2 | v>>4
	}
	for side := 32; side > 0; side /= 2 {
		blocks := (side + 3) / 4
		for y := side - 1; y >= 0; y-- {
			for x := 0; x < side; x += 4 {
				b := data[8*(y/4*blocks+x/4):]
				a, c := binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:])
				p, q := channel(a), channel(c)
				colors := [4]int{p, q, (2*p + q) / 3, (p + 2*q) / 3}
				if a <= c {
					colors[2], colors[3] = (p+q)/2, 0
				}
				bits := b[4+y%4]
				for range min(4, side) {
					out.WriteByte(byte(colors[bits&3]))
					bits >>= 2
				}
			}
		}
		data = data[blocks*blocks*8:]
	}
}
