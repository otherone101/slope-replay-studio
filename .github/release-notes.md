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

## Changes in 0.1.2

- Automatically find and remember compatible local Slope Plus 1.3.1 WebGL data at startup.
- Import meshes, textures and the HUD font directly in Go. Python and UnityPy are no longer required.
- Skip incompatible files during detection and keep the manual file picker available.

Game data stays on your computer. Without a compatible local copy, the player uses its outline view.

`SHA256SUMS` lists the checksums for all nine downloads.
