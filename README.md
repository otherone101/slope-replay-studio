<img src="resources/icon.png" width="96" height="96" alt="">

# Slope Replay Studio

A desktop player for Slope Plus 1.3.1 replays (`.rply` files). Watch a run from the recorded camera or a chase or overhead camera, step through it frame by frame, look at its stats, and export clips as MP4 video.

It is a native app built with [MyGo](https://github.com/egoist/mygo): playback works offline, and only the optional FFmpeg installer accesses the network. Playback is read-only, so replay files are never changed.

> Slope Replay Studio is an unofficial fan project. It is not affiliated with or endorsed by the makers of Slope or Slope Plus, and it does not include any of the game's files. To get the game's own look, point it at a copy of the game's data you already have (see [Game data](#game-data)).

## Install

Download the file for your system from the [latest release](https://github.com/otherone101/slope-replay-studio/releases/latest):

| System | File | Notes |
| --- | --- | --- |
| Windows (x64) | `slope-replay-studio-setup-<version>-amd64.exe` | Installer. The app is unsigned, so Windows SmartScreen may ask you to confirm (More info › Run anyway). |
| Windows (x64), no install | `slope-replay-studio-<version>-windows-portable.exe` | Run it from anywhere. Same SmartScreen note. |
| macOS (Apple silicon and Intel) | `slope-replay-studio-<version>.dmg` | Open it and drag the app to Applications. The app is unsigned: the first time, right-click it and choose Open, or allow it in System Settings › Privacy & Security. |
| Debian, Ubuntu | `slope-replay-studio_<version>_amd64.deb` (or `arm64`) | `sudo apt install ./slope-replay-studio_<version>_amd64.deb` |
| Fedora, openSUSE | `slope-replay-studio-<version>-1.x86_64.rpm` (or `aarch64`) | `sudo dnf install ./slope-replay-studio-<version>-1.x86_64.rpm` |
| Other Linux | `slope-replay-studio-<version>-linux-amd64.tar.gz` (or `arm64`) | Unpack and run `./install.sh`, which installs for your user in `~/.local`. Needs GTK 4. |

The packages register `.rply` files with the app, so you can double-click a replay to open it.

Optional extras:

- **Settings › General › Install FFmpeg** downloads a private copy from [FFmpeg-Builds](https://github.com/FFmpeg-Builds/FFmpeg-Builds) on Linux and Windows or [ffmpeg-static](https://github.com/eugeneware/ffmpeg-static) on macOS. Click again to cancel. The app verifies the archive size and SHA-256 before installing just the executable in the `bin` folder beside its settings. No admin access or PATH changes are needed. Remove that executable to return to the FFmpeg on PATH or the operating system encoder.

## Open a replay

Start the app and drop a `.rply` file on the window, press Ctrl+O (⌘O on a Mac), or use **File › Open Replay…**. You can also pass a replay's path on the command line:

```sh
slope-replay-studio "/path/to/a run.rply"
```

## Game data

1. Download **SlopePlus1.3.1.zip** from the [creator’s itch.io page](https://coweggs.itch.io/slope-plus). Leave the ZIP in Downloads. There’s no need to extract it or run the game.
2. Launch or restart Replay Studio. On Windows, macOS and Linux, the player reads the models, textures and HUD font directly from the ZIP without Python.
3. If the file was renamed or saved elsewhere, use **File › Locate Game Data…** and select the ZIP.

The player checks the saved location first, then the folder of a replay passed at launch, the executable folder, the working directory, Downloads, Games and the itch app library. It also checks folders with “slope” in their names one level inside Downloads, Games and the itch library. Existing WebGL imports still work. The player checks for `SlopePlus1.3.1Web.data.unityweb` or its `.data` variant directly and under `Build`, `web/Build` and `WebGL/Build`.

The player remembers the first verified match. Set `SLOPE_PLUS_BUNDLE` to the ZIP or WebGL file path to override detection for one launch. Only the known 1.3.1 builds are supported. Without a compatible file the player uses its outline view.

The app caches a compressed scene in the user cache directory under `slope-replay-studio`. Delete that folder to force a fresh import. The original file is read-only.

## Using the player

The replay fills the window. The menu bar (File, Playback, Clip, View, Help) has every command. The game-styled **Menu** button at the top right opens a quick menu. The transport bar sits over the bottom of the replay. It fades out after 3 seconds without input, or after the time set in Settings, and comes back when you move the pointer or press a key.

Hover over the speed graph to see the time and score. Click or drag on it to seek. Scrubbing pauses playback and resumes it when you let go. The speed button resets playback to 1×.

These are the default keys. You can change any of them in **Settings › Keys**.

| Key | Action |
| --- | --- |
| Space | Play or pause. At the end, play restarts the run. |
| Left / Right | Pause and step one recorded sample backward or forward |
| J / L | Jump five seconds backward or forward |
| Home / End | Go to the first or last sample |
| Up / Down / 1 | Speed up, slow down, or reset the speed (0.1× to 8×) |
| I / O / X | Set the clip's in point, set a later out point (the clip then loops), or clear the clip. Seeking outside a finished clip clears it. |
| E | Export the clip (or from the in point to the end, or the whole replay) as an MP4 |
| C | Cycle through the Recorded, Overhead and Chase cameras |
| H | Show or hide the game HUD: score, run timer, velocity, missed points and input keys |
| S | Show or hide the run's statistics and splits |
| F11 | Enter or leave full screen |
| Ctrl+O (⌘O on a Mac) | Open a replay |
| M | Open or close the quick menu |
| , | Open or close Settings |
| / | Show the keyboard shortcuts (Settings › Keys) |
| Esc | Close a panel, or leave full screen when no panel is open. Esc also cancels an export. |

Recorded mode uses the camera position, direction and field of view captured in the replay, so the ball can leave the view. Chase and Overhead follow the ball with smoothing.

## Clips and MP4 export

Set a clip with I (in) and O (out), or with the In, Out and Export buttons that appear beside the speed controls in wider windows. Then export it with E, **File › Export Clip as MP4…** or **Clip › Export Clip as MP4…**. Without a clip, the whole replay is exported.

The export plays the clip at normal speed with the current camera, and with the game HUD unless Settings hides it. It uses the size, frame rate and quality set in Settings (1920×1080 at 60 fps, High, by default), up to 3840×2160 and 240 fps. Above 60 fps, frames between recorded samples are interpolated, as in playback. There is no sound, as replays have none.

Frames are drawn off screen on the GPU (Vulkan, Direct3D 11 or Metal), three at a time, or on the CPU where no GPU renderer starts. On the GPU, a shader also converts each frame to NV12, the YUV layout H.264 encoders take, so the CPU only reads back 1.5 bytes a pixel and ffmpeg converts nothing. A one-time self-check confirms the GPU does this correctly, and exports convert on the CPU instead if it doesn't. Frames reach ffmpeg on a separate thread while the next ones draw, and the GPU encoders run at presets that keep up with the renderer. With ffmpeg installed, the export uses the first H.264 encoder that works on your machine, tried in this order:

1. NVENC (NVIDIA)
2. AMF and Quick Sync on Windows, then Media Foundation
3. VA-API, Quick Sync and AMF on Linux
4. VideoToolbox on macOS
5. x264 on the CPU

If a GPU encoder can't handle the chosen size and frame rate, the export is redone with x264. Without ffmpeg, or with the System encoder chosen, it uses the operating system's encoder (Media Foundation, AVFoundation or GStreamer).

## Settings

Open Settings with **File › Settings…**, the quick menu or the comma key. They are saved as JSON in your user configuration folder:

- `~/.config/slope-replay-studio/settings.json` on Linux
- `%AppData%\slope-replay-studio\settings.json` on Windows
- `~/Library/Application Support/slope-replay-studio/settings.json` on macOS

| Setting | Values |
| --- | --- |
| Renderer | Auto (GPU when the window draws on one), GPU, CPU |
| Playback rate | Display refresh (default), up to 144, 240, 360 or 500 fps, or unlimited. Rates above the display's refresh take effect at the next launch. On Windows they allow tearing; on macOS the window server still composites once per refresh. On Linux, GTK always paces windows to the display, so playback runs at the display's refresh rate at most. |
| Frame time | Show how long each frame takes to draw, how many frames a second are shown, and how many frames the window has presented in the last second and since it opened |
| Hide controls | After 3, 5 or 10 seconds, or never |
| Export size | 1280×720, 1920×1080, 2560×1440, 3840×2160 |
| Export rate | 30, 60, 120, 144 or 240 fps |
| Encoder | GPU first (the order above), x264 on the CPU, or the system encoder |
| Quality | Standard, High, Maximum |
| Export HUD | Shown or hidden in exports |

On the **Keys** tab, click an action and press its new key. Modifiers such as Shift and Ctrl work. Backspace leaves the action with no key and Esc cancels. If another action already had that key, it loses it, and the panel tells you which action that was. **Reset to defaults** puts every key back.

## Command-line options

| Option | Effect |
| --- | --- |
| `-fullscreen` | Start in full screen |
| `-renderer auto\|gpu\|cpu` | Override the renderer setting for this run only |
| `-bench 10s` | Play the replay given on the command line at 8× for that long, print the renderer, the frames shown and the time each frame took to draw, then quit |
| `-shot file.png` | With `-bench`, also save the window's last frame |

## How it works

**Replays.** The reader handles the little-endian version 1 `.rply` format that Slope Plus 1.3.1 writes:

- An 85-byte header gives the metadata length, the sample count and the speed-up index count. The metadata holds the final score, missed points, peak and average velocity and split times, which the Run Stats panel shows.
- Each 28-byte directory entry gives an offset, a millisecond timestamp and the ball's position.
- At that offset, a 61-byte block holds the ball's rotation, the input bits, the camera pose and field of view, the signed speed and the score. Positions and field of view are interpolated between timestamps, and rotations along the shorter arc.
- Scene records give each obstacle's position, type and spawn and despawn times. Moving obstacles read their position from the variable-length data after each sample's fixed block.

**Rendering.** Every material in the game is Unity's Unlit/Texture shader on a 32×32 texture, with no lighting, fog or post effects. The renderer reproduces that shader: bilinear filtering inside the nearest of the game's own mip levels, perspective-correct texture coordinates, depth testing and the camera's 0.3 to 2000 clip range. There are two renderers with the same output:

- MyGo has no 3D pipeline, so the GPU renderer is a fragment shader that MyGo compiles for whichever API draws the window: Direct3D 11 on Windows, OpenGL on Linux, Metal on macOS and Vulkan for exports. It works on AMD, NVIDIA and Intel GPUs. For each frame the CPU projects the visible triangles and lists those touching each 32×32-pixel tile. One instanced draw then finds the nearest triangle under each pixel and textures it.
- The software renderer is a multithreaded rasterizer for machines without a GPU renderer. While playing, it lowers its resolution when a frame takes over 12 ms.

Neither renderer antialiases geometry edges. The game itself uses 2× MSAA at its High quality level.

**HUD.** The overlay follows the game's own layout, scaled from its 600×700 reference resolution: the timer, velocity and missed points at the top left, the score at the top centre, and the W, A, S and D input keys at the bottom right. Like the game's replay playback, the keys light from the recorded input bits: A from bit 1, D from bit 2, W from bit 4 and S from bit 8. A released key is dim green; a held key is bright green. The HUD timer stops at the recorded death, while the timeline continues through the fall.

## Limitations

- Only Slope Plus 1.3.1 replays in the format above are supported. Files must have increasing timestamps starting at zero. Files over 128 MiB or over one million samples are refused.
- Builds are unsigned.

## Releases

Pushing a version tag, such as `v0.2.0`, runs the GitHub Actions workflow in `.github/workflows/release.yml`. It tests the app, builds the Linux and Windows packages on Linux and the macOS disk image on macOS, and publishes a release with them and their checksums. The tag sets the version.

## Build from source

You need Go 1.27.5 or later. MyGo needs no cgo, so any system can build for every platform.

```sh
go build -o slope-replay-studio .     # a binary for this machine
go run . "/path/to/a run.rply"        # or run directly
```

Release packages are built with MyGo's own tool, which `go.mod` pins. The app's name, version and file association live in `mygo.json`, and its icon is `resources/icon.png`.

```sh
go tool mygo build -platform linux/amd64,linux/arm64,windows/amd64,darwin/universal
```

The output goes to `build/<os>-<arch>/`. Windows installers need NSIS (`makensis`). macOS disk images and signing need a Mac; elsewhere you get an unsigned `.app`.

## Tests

```sh
go vet ./...
go test ./...
go test -race ./...
```

The tests run headless with MyGo's in-memory renderer, so no window opens. They cover:

- the replay reader and malformed data
- playback, seeking, looping and the cameras
- the controls, the settings file and key rebinding
- the playback frame caps and the HUD key colours
- the software rasterizer's edge and mipmap rules
- the GPU shader, run through MyGo's CPU interpreter and, where Vulkan has a device, on the GPU, and compared with the software rasterizer
- with ffmpeg and ffprobe, MP4 exports at 30 and 240 fps, the x264 fallback and cancelled exports

Some tests need a specific recording and the game data. They look for the recording at `replays/(Auto) Last Run.rply`, or at the path in `SLOPE_TEST_REPLAY`. They find the game data the same way the app does (`SLOPE_PLUS_BUNDLE` or the saved setting), and skip when either is missing. Their expected values belong to the run the project was developed with. The `replays/` folder is ignored by Git.
