package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/woozymasta/bcn"
)

const gameZip = "SlopePlus1.3.1.zip"

// Read only the three known Unity resources. Never extract paths or run
// executables from the archive. Check each byte layout before using offsets.
func importGameZip(f *os.File) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 64<<20 {
		return nil, wrongBuild
	}
	archive, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, err
	}
	read := func(name string, size uint64, digest string) ([]byte, error) {
		for _, entry := range archive.File {
			if entry.Name != "SlopePlus1.3.1/Slope Plus_Data/"+name {
				continue
			}
			if entry.UncompressedSize64 != size || !entry.Mode().IsRegular() {
				return nil, wrongBuild
			}
			r, err := entry.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			data, err := io.ReadAll(io.LimitReader(r, int64(size)+1))
			if err != nil {
				return nil, err
			}
			if uint64(len(data)) != size || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
				return nil, wrongBuild
			}
			return data, nil
		}
		return nil, wrongBuild
	}
	shared, err := read("sharedassets0.assets", 1299704, "c0b1d0ce3242bb9bcbcc678cd8aae8f400c6d5a15ca384f30da94904dd6e37e5")
	if err != nil {
		return nil, err
	}
	resources, err := read("Resources/unity default resources", 3723732, "26a432bd5dc1f76ce9ae5cfc656fc15a8b1679c13a1912da76888ac59886dc26")
	if err != nil {
		return nil, err
	}
	stream, err := read("sharedassets0.assets.resS", 15661480, "1f73f85ec69bfe3b98a295f594ceda9134b61a4af9d04ae9c1adff463a341b3f")
	if err != nil {
		return nil, err
	}
	// Match each WebGL material to the Windows build's streamed BC7 data.
	textures := map[int][]byte{}
	for _, mat := range []struct{ web, offset, channel int }{
		{4947784, 4825428, 0}, {4948592, 4826820, 1}, {9029052, 9447748, 0},
		{15235848, 15656792, 1}, {15237568, 15659576, 1},
	} {
		chain, err := decodeBC7Levels(stream[mat.offset:mat.offset+1392], mat.channel)
		if err != nil {
			return nil, err
		}
		textures[mat.web] = chain
	}
	return sceneRecords(shared, resources, textures), nil
}

func decodeBC7Levels(data []byte, channel int) ([]byte, error) {
	var out bytes.Buffer
	for side := 32; side > 0; side /= 2 {
		// Even a 1x1 mip occupies a complete 4x4 block.
		width := max(4, side)
		pixels, err := bcn.DecodeBC7(data[:width*width], width, width)
		if err != nil {
			return nil, err
		}
		for y := side - 1; y >= 0; y-- {
			for x := range side {
				out.WriteByte(pixels[(y*width+x)*4+channel])
			}
		}
		data = data[width*width:]
	}
	return out.Bytes(), nil
}
