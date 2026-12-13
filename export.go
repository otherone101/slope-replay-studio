package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/ui"
)

// exportJob encodes a clip in the background: MyGo's video renderer
// draws each frame offscreen, on the GPU (Vulkan, Direct3D 11 or Metal)
// where there is one, with the same scene and HUD as the window, and an
// H.264 encoder writes the MP4: the GPU's own (NVENC, AMF, Quick Sync,
// VA-API, VideoToolbox, Media Foundation) through ffmpeg where one works,
// else x264, else the system's encoder.
type exportJob struct {
	path          string
	from, to      float64
	frames, fps   int
	width, height int
	done          atomic.Int64
	finished      chan error
	ctx           context.Context
	cancel        context.CancelFunc
	mode          int
	hidden        bool
	models        [ballMesh + 1]*mesh
	haveMeshes    bool
	run           *replay
	prefs         settings
	// x264 has the job encode with x264, after a GPU's encoder failed.
	x264 bool

	mu       sync.Mutex
	stage    string // what the job is doing, for the progress panel
	renderer string
	encoder  string
}

func (job *exportJob) status() (stage, renderer, encoder string) {
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.stage, job.renderer, job.encoder
}

// encoderLabel returns the label of the encoder that started, if one did.
func (job *exportJob) encoderLabel() string { _, _, e := job.status(); return e }

func (job *exportJob) set(stage, renderer, encoder string) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if stage != "" {
		job.stage = stage
	}
	if renderer != "" {
		job.renderer = renderer
	}
	if encoder != "" {
		job.encoder = encoder
	}
}

// clip returns the range an export covers: the in–out clip, from in to
// the end when only in is set, or else the whole replay.
func (a *player) clip() (float64, float64) {
	switch {
	case a.out > 0:
		return a.in, a.out
	case a.marked:
		return a.in, a.run.end()
	}
	return 0, a.run.end()
}

// chooseExport asks where to save the clip, then encodes it.
func (a *player) chooseExport() {
	if a.saving != nil {
		return
	}
	a.playing = false
	from, to := a.clip()
	a.saving = make(chan string, 1)
	go func(ch chan string) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "Export clip", DefaultPath: clipName(a.run, from, to), ButtonLabel: "Export",
			Filters: []mygo.FileFilter{{Name: "MP4 video", Extensions: []string{"mp4"}}}, CreateDirectories: true})
		if err != nil {
			path = ""
		}
		ch <- path
	}(a.saving)
}

// startExport encodes the current clip to path in the background.
func (a *player) startExport(path string) {
	if !strings.EqualFold(filepath.Ext(path), ".mp4") {
		path += ".mp4"
	}
	from, to := a.clip()
	a.export = a.newExport(path, from, to)
	go func(job *exportJob) { job.finished <- job.encode() }(a.export)
}

func (a *player) newExport(path string, from, to float64) *exportJob {
	w, h, fps := a.prefs.exportSize()
	job := &exportJob{path: path, from: from, to: to, fps: fps, width: w, height: h,
		frames: max(1, int((to-from)*float64(fps)/1000)+1), finished: make(chan error, 1),
		mode: a.mode, hidden: a.prefs.ExportHUD == "off", run: a.run, prefs: a.prefs, stage: "Starting"}
	if a.meshes != nil {
		job.models, job.haveMeshes = a.meshes.models, true
	}
	job.ctx, job.cancel = context.WithCancel(context.Background())
	return job
}

var errCancelled = errors.New("export cancelled")

// errEncoder marks a failure of the encoder rather than of the renderer.
var errEncoder = errors.New("encoder")

// encode renders and encodes the clip, falling back from the GPU to the
// CPU renderer when no GPU renderer starts.
func (job *exportJob) encode() error {
	gpu := job.prefs.Renderer != "cpu"
	err := job.encodeWith(gpu)
	if err != nil && job.prefs.Renderer == "auto" && job.done.Load() == 0 && job.ctx.Err() == nil && !errors.Is(err, errEncoder) {
		gpu = false
		err = job.encodeWith(gpu)
	}
	// A GPU's encoder can refuse what x264 takes, as 4K at 240 frames a
	// second, beyond the H.264 levels hardware encodes: x264 then.
	if errors.Is(err, errEncoder) && job.ctx.Err() == nil && job.prefs.Encoder == "auto" && !job.x264 && job.encoderLabel() != "x264 (CPU)" {
		job.x264 = true
		job.done.Store(0)
		err = job.encodeWith(gpu)
	}
	if job.ctx.Err() != nil {
		os.Remove(job.path)
		return errCancelled
	}
	return err
}

func (job *exportJob) encodeWith(gpu bool) error {
	ffmpeg := ffmpegPath()
	if job.prefs.Encoder == "system" || ffmpeg == "" {
		return job.systemVideo(gpu)
	}
	job.set("Finding an encoder", "", "")
	enc := encoders[len(encoders)-1] // x264
	if job.prefs.Encoder == "auto" && !job.x264 {
		enc = bestEncoder(ffmpeg)
	}
	_, crf := job.prefs.bitsPerPixel()
	bitrate := job.bitrate()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	args = append(args, enc.input...)
	// The frames are NV12 of BT.709 in the limited range, which the input
	// says so the video is tagged as such and nothing is converted.
	args = append(args, "-f", "rawvideo", "-pix_fmt", "nv12", "-s", fmt.Sprintf("%dx%d", job.width, job.height),
		"-r", fmt.Sprint(job.fps), "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709",
		"-color_range", "tv", "-i", "-")
	args = append(args, enc.output(bitrate, crf, job.prefs.Quality)...)
	args = append(args, "-movflags", "+faststart", job.path)
	cmd := exec.CommandContext(job.ctx, ffmpeg, args...)
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", errEncoder, err)
	}
	job.set("", "", enc.label)
	// The frames go to ffmpeg from a goroutine of their own while the GPU
	// draws the next ones: as NV12 the GPU packed, or converted to NV12 on
	// all cores from the CPU renderer's RGBA.
	packed := gpu && gpuPacks()
	frames := make(chan *image.RGBA, 4)
	written := make(chan error, 1)
	var failed atomic.Bool
	go func() {
		buf := make([]byte, job.width*job.height*3/2)
		var err error
		for img := range frames {
			if err != nil {
				continue // drain what was drawn
			}
			out := img.Pix
			if !packed {
				rgbaToNV12(buf, img.Pix, job.width, job.height)
				out = buf
			}
			if _, e := in.Write(out); e != nil {
				err = fmt.Errorf("%w: %v", errEncoder, e)
				failed.Store(true)
			}
		}
		written <- err
	}()
	err = job.renderFrames(gpu, packed, func(img *image.RGBA) error {
		if failed.Load() {
			return errEncoder
		}
		select {
		case frames <- img:
			return nil
		case <-job.ctx.Done():
			return job.ctx.Err()
		}
	})
	close(frames)
	if e := <-written; e != nil && (err == nil || errors.Is(err, errEncoder)) {
		err = e
	}
	in.Close()
	werr := cmd.Wait()
	switch {
	case werr != nil && job.ctx.Err() == nil && (err == nil || errors.Is(err, errEncoder)):
		err = fmt.Errorf("%w: ffmpeg %v %s", errEncoder, werr, strings.TrimSpace(stderr.String()))
	case err != nil && werr == nil:
		os.Remove(job.path) // a renderer that failed left a partial file
	}
	return err
}

// composition is the clip as MyGo's video renderer draws it: a player of
// its own at each frame's time.
//
// Packed, the GPU draws each frame as NV12 four bytes a pixel, in an
// image a quarter as wide and one and a half times as high (nv12Shader).
func (job *exportJob) composition(gpu, packed bool) render.Composition {
	w, h := job.width, job.height
	if packed {
		w, h = job.width/4, job.height*3/2
	}
	// Packed bytes are not colours: on a transparent background the GPU
	// writes them as they are, alpha too.
	return render.Composition{Width: w, Height: h, FPS: float64(job.fps), Frames: job.frames, Transparent: packed,
		View: func(f render.Frame) {
			p := &player{run: job.run, mode: job.mode, hidden: job.hidden, rate: 4, exporting: true, gpu: gpu, prefs: job.prefs}
			if packed {
				p.packed = &packer{canvas: ui.NewCanvas(job.width, job.height), w: job.width, h: job.height}
			}
			if job.haveMeshes {
				p.meshes = &meshView{models: job.models}
			}
			p.view()
			ui.Effect(func() {
				p.ms = min(job.to, job.from+float64(f.Index())*1000/float64(job.fps))
				p.panel.Repaint()
			})
		}}
}

func (job *exportJob) options(gpu bool) render.Options {
	o := render.Options{Renderer: render.CPU, Workers: exportWorkers(gpu), ConstantFrameRate: true,
		Progress: func(pr render.Progress) {
			job.done.Store(int64(pr.Done))
			job.set("Encoding", pr.Renderer, "")
		}}
	if gpu {
		o.Renderer = render.GPU
	}
	return o
}

// exportWorkers is how many frames an export draws at once, each on a
// thread of its own. On the GPU, a few at once keep it busy while each
// frame's triangles are prepared, read back and handed on: three draw
// 1080p frames 1.8 times as fast as one on an integrated GPU, and more add
// little. The CPU renderer takes half the cores, leaving the rest to the
// encoder.
func exportWorkers(gpu bool) int {
	if gpu {
		return max(1, min(3, runtime.NumCPU()/2))
	}
	return max(1, min(8, runtime.NumCPU()/2))
}

// renderFrames draws each frame and hands its pixels to fn: RGBA, or
// packed, NV12 in the image's bytes.
func (job *exportJob) renderFrames(gpu, packed bool, fn func(*image.RGBA) error) error {
	job.set("Rendering", "", "")
	return render.Frames(job.ctx, job.composition(gpu, packed), job.options(gpu), func(_ int, img *image.RGBA) error { return fn(img) })
}

// systemVideo encodes with the system's media framework: Media
// Foundation on Windows, AVFoundation on macOS, GStreamer on Linux, in
// hardware where they have it; on macOS the frames never leave the GPU.
func (job *exportJob) systemVideo(gpu bool) error {
	job.set("Rendering", "", "System encoder")
	o := job.options(gpu)
	if runtime.GOOS == "darwin" {
		o.Workers = 1 // one drawer encodes straight from the GPU's memory
	}
	o.Encoder = render.System
	o.Bitrate = job.bitrate()
	err := render.Video(job.ctx, job.composition(gpu, false), job.path, o)
	if err != nil && job.done.Load() > 0 {
		err = fmt.Errorf("%w: %v", errEncoder, err)
	}
	return err
}

// bitrate is what the hardware and system encoders are given: the
// quality's bits a pixel and frame up to 60 frames a second, and fewer a
// frame above, as frames that close together differ less.
func (job *exportJob) bitrate() int {
	bpp, _ := job.prefs.bitsPerPixel()
	fps := float64(job.fps)
	if fps > 60 {
		fps = 60 * math.Pow(fps/60, .6)
	}
	return int(bpp * float64(job.width*job.height) * fps)
}

// encoder is an ffmpeg H.264 encoder and how to call it.
// output takes the bitrate, x264's constant rate factor and the quality
// setting; the input is NV12.
type encoder struct {
	name, label string
	input       []string
	output      func(bitrate, crf int, quality string) []string
}

func hardware(name, label string, extra func(quality string) []string) encoder {
	return encoder{name: name, label: label, output: func(bitrate, _ int, quality string) []string {
		args := []string{"-c:v", name, "-b:v", fmt.Sprint(bitrate), "-maxrate", fmt.Sprint(bitrate * 3 / 2),
			"-bufsize", fmt.Sprint(bitrate * 2)}
		if extra != nil {
			args = append(args, extra(quality)...)
		}
		return args
	}}
}

// pick returns the value for a quality setting: standard, high or max.
func pick(quality, standard, high, maxi string) string {
	switch quality {
	case "standard":
		return standard
	case "max":
		return maxi
	}
	return high
}

// encoders are tried in order: the GPUs' own, then x264, which is last.
//
// Each GPU encoder runs at the preset that keeps it well ahead of the
// renderer, and x264 at a faster preset than its default for Standard and
// High, whose constant rate factor keeps the quality.
var encoders = func() []encoder {
	nvenc := hardware("h264_nvenc", "NVENC (NVIDIA GPU)", func(q string) []string {
		return []string{"-preset", pick(q, "p2", "p4", "p6"), "-tune", "hq", "-rc", "vbr"}
	})
	amf := hardware("h264_amf", "AMF (AMD GPU)", func(q string) []string {
		return []string{"-quality", pick(q, "speed", "balanced", "quality"), "-rc", "vbr_peak"}
	})
	qsv := hardware("h264_qsv", "Quick Sync (Intel GPU)", func(q string) []string {
		return []string{"-preset", pick(q, "veryfast", "fast", "medium")}
	})
	list := []encoder{nvenc}
	switch runtime.GOOS {
	case "windows":
		list = append(list, amf, qsv, hardware("h264_mf", "Media Foundation (GPU)", func(string) []string {
			return []string{"-hw_encoding", "1"}
		}))
	case "darwin":
		list = append(list, hardware("h264_videotoolbox", "VideoToolbox (GPU)", nil))
	default:
		if dev := renderNode(); dev != "" {
			vaapi := encoder{name: "h264_vaapi", label: "VA-API (GPU)", input: []string{"-vaapi_device", dev},
				output: func(bitrate, _ int, _ string) []string {
					// The NV12 frames are uploaded to the GPU as they are.
					return []string{"-vf", "hwupload", "-c:v", "h264_vaapi", "-b:v", fmt.Sprint(bitrate),
						"-maxrate", fmt.Sprint(bitrate * 3 / 2), "-bufsize", fmt.Sprint(bitrate * 2)}
				}}
			list = append(list, vaapi)
		}
		list = append(list, qsv, amf)
	}
	return append(list, encoder{name: "libx264", label: "x264 (CPU)", output: func(_, crf int, q string) []string {
		return []string{"-c:v", "libx264", "-preset", pick(q, "veryfast", "faster", "medium"), "-crf", fmt.Sprint(crf), "-pix_fmt", "yuv420p"}
	}})
}()

// renderNode returns the first DRM render node, which VA-API encodes on.
func renderNode() string {
	nodes, _ := filepath.Glob("/dev/dri/renderD*")
	if len(nodes) == 0 {
		return ""
	}
	return nodes[0]
}

var (
	bestMu   sync.Mutex
	bestPath string
	best     encoder
	bestName atomic.Value
)

// bestEncoder returns the first encoder that encodes a short test clip on
// this machine, testing once.
func bestEncoder(ffmpeg string) encoder {
	bestMu.Lock()
	defer bestMu.Unlock()
	if bestPath != ffmpeg {
		bestPath = ffmpeg
		best = encoders[len(encoders)-1]
		for _, e := range encoders[:len(encoders)-1] {
			if works(ffmpeg, e) {
				best = e
				break
			}
		}
		bestName.Store(best.label)
	}
	return best
}

// encoderName is the encoder exports use, once known.
func encoderName() string {
	name, _ := bestName.Load().(string)
	return name
}

func works(ffmpeg string, e encoder) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin"}, e.input...)
	args = append(args, "-f", "lavfi", "-i", "color=c=green:s=256x256:d=0.2:r=30,format=nv12")
	args = append(args, e.output(1_000_000, 23, "high")...)
	args = append(args, "-f", "null", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	hideWindow(cmd)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run() == nil
}
