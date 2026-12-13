package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/egoist/mygo/ui"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFFInstall(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write([]byte("test executable"))
	z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) }))
	defer srv.Close()
	b := ffBuild{srv.URL + "/test.gz", "bad", int64(buf.Len())}
	dst := filepath.Join(t.TempDir(), "bin", "ffmpeg")
	if b.install(t.Context(), dst, io.Discard) == nil {
		t.Fatal("accepted bad digest")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("published bad download")
	}
	b.digest = fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	if err := b.install(t.Context(), dst, io.Discard); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dst); string(data) != "test executable" {
		t.Fatal("wrong executable")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if b.install(ctx, dst, io.Discard) == nil {
		t.Fatal("ignored cancellation")
	}
}
func TestFFButton(t *testing.T) {
	if currentBuild.size == 0 {
		t.Skip()
	}
	a := &player{prefs: defaultSettings(), settingsOpen: true}
	u := ui.NewTester(a.view, 820, 500)
	defer u.Close()
	u.Frame()
	b := ffButton(820, 500)
	if a.settingsHit(820, 500, b.X+2, b.Y+2) != "ffmpeg" {
		t.Fatal("missing install button")
	}
}
func TestFFLive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test isolates Linux config directory")
	}
	if os.Getenv("SLOPE_TEST_INSTALL") == "" {
		t.Skip()
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PATH", "")
	if err := currentBuild.install(t.Context(), privateFFmpeg(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if ffmpegPath() != privateFFmpeg() {
		t.Fatal("missing private encoder")
	}
	cmd := exec.Command(ffmpegPath(), "-v", "error", "-f", "lavfi", "-i", "color=size=320x240", "-frames:v", "3", "-c:v", "libx264", filepath.Join(t.TempDir(), "test.mp4"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
