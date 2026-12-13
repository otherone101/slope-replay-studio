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

## Changes in 0.1.1

- Install FFmpeg from Settings › General for the current user. Downloads are verified before installation.
- Export clips with parallel rendering and GPU color conversion on supported devices.
- Reuse compressed local scene data on startup and reduce CPU work when preparing GPU frames.
- Match the portable Windows filename to its checksum entry.

The first game data import uses Python 3.11+ with UnityPy. `SHA256SUMS` lists the files' checksums.
