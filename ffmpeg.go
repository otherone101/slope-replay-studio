package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ulikunitz/xz"
)

type ffBuild struct {
	url, digest string
	size        int64
}

const buildsURL = "https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n9.1-7-gb19b76de55-"
const macURL = "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffmpeg-darwin-"

var ffBuilds = map[string]ffBuild{
	"linux/amd64":   {buildsURL + "linux64-gpl-9.1.tar.xz", "1baa4ab43583a6c9882e7c7e61ed3bf16f8f09254c9a4265d616c30fe1fdf173", 64532092},
	"linux/arm64":   {buildsURL + "linuxarm64-gpl-9.1.tar.xz", "4d1269102e02fc809d6564c8c914b955e8210c7cda4a0ae6abaa8601a6388c0f", 54513760},
	"windows/amd64": {buildsURL + "win64-gpl-9.1.zip", "9eed0a1d7afe36f2ecb44c03104a545c62ef87cc017f7d862ea18bffe0204a14", 204967991},
	"darwin/arm64":  {macURL + "arm64.gz", "8923876afa8db5585022d7860ec7e589af192f441c56793971276d450ed3bbfa", 19246198},
	"darwin/amd64":  {macURL + "x64.gz", "929b375c1182d956c51f7ac25e0b2b0411fb01f6f407aa15c9758efeb4242106", 25296431},
}
var currentBuild = ffBuilds[runtime.GOOS+"/"+runtime.GOARCH]

func privateFFmpeg() string {
	config := settingsPath()
	if config == "" {
		return ""
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(config), "bin", name)
}
func ffmpegPath() string {
	if p, err := exec.LookPath(privateFFmpeg()); err == nil {
		return p
	}
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	return p
}

type ffInstall struct {
	downloaded atomic.Int64
	done       chan error
	cancel     context.CancelFunc
}

func (j *ffInstall) Write(p []byte) (int, error) { j.downloaded.Add(int64(len(p))); return len(p), nil }
func (a *player) installFFmpeg() {
	if a.installing != nil {
		a.installing.cancel()
		return
	}
	dst := privateFFmpeg()
	if dst == "" || currentBuild.url == "" {
		a.message = "Install FFmpeg on PATH for this system."
		return
	}
	if _, err := exec.LookPath(dst); err == nil {
		a.message = "FFmpeg is already installed for this app."
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	j := &ffInstall{done: make(chan error, 1), cancel: cancel}
	a.installing = j
	go func() { defer cancel(); j.done <- currentBuild.install(ctx, dst, j) }()
}

func (b ffBuild) install(ctx context.Context, dst string, progress io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New(resp.Status)
	}
	dir := filepath.Dir(dst)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	archive, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(archive, hash, progress), io.LimitReader(resp.Body, b.size+1))
	if err != nil {
		return err
	}
	if n != b.size || fmt.Sprintf("%x", hash.Sum(nil)) != b.digest {
		return errors.New("FFmpeg download failed verification")
	}
	if _, err = archive.Seek(0, 0); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, "install-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	if err = b.extract(archive, out); err != nil {
		return err
	}
	if err = out.Chmod(0700); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(out.Name(), dst)
}

// Only copy the executable to a fixed destination. Never unpack archive paths.
func (b ffBuild) extract(f *os.File, w io.Writer) error {
	copyBinary := func(r io.Reader) error {
		const limit = 512 << 20
		n, err := io.Copy(w, io.LimitReader(r, limit+1))
		if err != nil {
			return err
		}
		if n == 0 || n > limit {
			return errors.New("invalid FFmpeg size")
		}
		return nil
	}
	switch {
	case strings.HasSuffix(b.url, ".zip"):
		z, err := zip.NewReader(f, b.size)
		if err != nil {
			return err
		}
		for _, entry := range z.File {
			if path.Base(entry.Name) == "ffmpeg.exe" && entry.Mode().IsRegular() {
				r, err := entry.Open()
				if err != nil {
					return err
				}
				defer r.Close()
				return copyBinary(r)
			}
		}
	case strings.HasSuffix(b.url, ".gz"):
		r, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer r.Close()
		return copyBinary(r)
	default:
		r, err := xz.NewReader(f)
		if err != nil {
			return err
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if h.Typeflag == tar.TypeReg && path.Base(h.Name) == "ffmpeg" {
				return copyBinary(tr)
			}
		}
	}
	return errors.New("FFmpeg missing from archive")
}
