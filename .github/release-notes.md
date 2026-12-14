A desktop player for Slope Plus 1.3.1 replays (`.rply`): watch a run from the recorded, chase or overhead camera, step through it, see its stats, and export clips as MP4 at up to 4K and 240 fps.

Slope Replay Studio is an unofficial fan project, not affiliated with the makers of Slope or Slope Plus, and it includes none of the game's files. For the game's own look, point it at a copy of the game's data you have (**File › Locate Game Data…**, see the README).

## Downloads

| System | File |
| --- | --- |
| Windows (x64) | `slope-replay-studio-setup-*-amd64.exe` (installer) or `*-windows-portable.exe` (no install) |
| macOS (Apple silicon and Intel) | `slope-replay-studio-*.dmg` |
| Debian, Ubuntu | `slope-replay-studio_*_amd64.deb` or `_arm64.deb` |
| Fedora, openSUSE | `slope-replay-studio-*.x86_64.rpm` or `.aarch64.rpm` |
| Other Linux | `slope-replay-studio-*-linux-amd64.tar.gz` or `-arm64.tar.gz`, then run `./install.sh` |

The builds are unsigned. On Windows, SmartScreen may ask you to confirm (More info › Run anyway). On macOS, right-click the app and choose Open the first time, or allow it in System Settings › Privacy & Security.

## Changes in 0.1.4

With **Settings › Frame time** shown, the readout now also counts frames: how many the window presented in the last second and how many it has drawn since it opened. The second's count keeps falling while playback is paused, instead of holding the number it had when the controls last redrew.

`SHA256SUMS` lists checksums for all nine packages.

## Changes in 0.1.3

Replay Studio can now read the official Windows ZIP on Windows, Linux and macOS. Download [Slope Plus from itch.io](https://coweggs.itch.io/slope-plus), leave `SlopePlus1.3.1.zip` in Downloads and launch Replay Studio. You can also select the ZIP through **File › Locate Game Data…**.

No extraction, Python installation or game launch is required. Existing WebGL imports continue to work.

`SHA256SUMS` lists checksums for all nine packages.

<details>
<summary>BC7 decoder license</summary>

MIT License

Copyright (c) 2026 Maxim Levchenko (WoozyMasta)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

</details>
