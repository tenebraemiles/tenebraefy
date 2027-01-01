<p align="center">
  <img src="assets/tenebraefy.svg" alt="Tenebraefy icon" width="128" height="128">
</p>

<h1 align="center">Tenebraefy</h1>

<p align="center">
  A native Qt 6 / KDE Frameworks 6 Spotify client for Linux and Windows 11, written in Go.
</p>

> [!CAUTION]
> **AI-Assisted Software — Use with Caution**
> This application was developed with AI assistance (**Antigravity** and **Claude**). While it is tested and functional, it has not undergone a formal independent audit and may still contain bugs, unexpected edge cases, or break if Spotify changes its internal protocols. Please use it with caution with your Spotify account.

Playback runs in-process through [go-librespot](https://github.com/devgianlu/go-librespot)
(patched under `third_party/`, see [third_party/README.md](third_party/README.md)),
and the interface uses [MIQT](https://github.com/mappu/miqt) with native
KDE Frameworks 6 (`KF6`) integration.

## Screenshots

### Home & Playing Now
![Tenebraefy Home view](docs/screenshots/home.png)

### Synced Lyrics
![Tenebraefy Synced Lyrics view](docs/screenshots/lyrics.png)

### Playlists & Filtering
![Tenebraefy Playlist view](docs/screenshots/playlist.png)

## Features

- Log in with a Spotify pairing code; credentials are remembered securely (`0600`)
- Native **KDE Frameworks 6** integration on Linux (Breeze style & icon theme, live Color Scheme switcher, `KStatusNotifierItem` Plasma tray, `KNotification` track alerts, `KMessageWidget` inline banners, `KDBusService` single-instance activation, `KAboutApplicationDialog`, and `KCrash`) and native **Windows 11** Qt 6 support (**WASAPI** audio, Per-Monitor DPI v2, system tray & toast notifications, Dark/Light/System color scheme switcher, crisp HiDPI vector icons, and authenticated single-instance activation)
- **MPRIS2** D-Bus support for Linux/Plasma media keys and lockscreen controls
- Starts on **Home** (Recently Played, Top Tracks, Top Artists) and restores your **Playing Now** list and track position **paused** on launch without autoplaying
- Full library browsing: **Liked Songs**, **Saved Albums**, **Followed Artists**, and **Playlists** (with instant disk caching on startup)
- Multi-type search across **Tracks**, **Albums**, **Artists**, and **Playlists**, plus dedicated **Album** and **Artist** pages with Back/Forward navigation history (`Alt+Left` / `Alt+Right`)
- Full track & playlist management: Like/Unlike heart button, right-click track context menus (Play, Add to Queue, Like/Unlike, Add to / Remove from Playlist, Go to Album, Go to Artist, Copy Spotify Link), Create / Rename / Delete playlists, and in-playlist filtering & column sorting
- **Spotify Connect** device picker to transfer playback between devices, plus appearing as a Spotify Connect device itself
- Playback controls: Play/Pause (`Space`), Previous/Next (`Ctrl+Left`/`Ctrl+Right`), seek, volume (`Ctrl+Up`/`Ctrl+Down`, mute toggle), shuffle (`Ctrl+S`), repeat (`Ctrl+R`), and a **Playing Now** queue dock
- Middle panel switches between Browse/Songs (`Ctrl+1`), Album Cover (`Ctrl+2`), and synced **Lyrics** (`Ctrl+3`, with LRCLIB fallback, exact-deadline highlighting, click-to-seek on any line, live ±ms sync adjustment, and customizable font)
- **Settings** (`Ctrl+,`): stream quality (96 / 160 / 320 kbps), volume normalization & album gain, crossfade (0–12 s), autoplay, lyrics sync offset & font picker, KDE tray, and track-change notifications

## Installation

Prebuilt packages for **Arch Linux**, **AppImage**, **Fedora (RPM)**, **Debian / Ubuntu (DEB)**, and **Windows 11 (Installer & Portable ZIP)** are available on the [Releases](https://github.com/tenebraemiles/tenebraefy/releases) page:

- **Arch Linux**: `sudo pacman -U tenebraefy-*.pkg.tar.zst`
- **Fedora**: `sudo dnf install ./tenebraefy-*.rpm`
- **Debian / Ubuntu**: `sudo apt install ./tenebraefy_*.deb`
- **AppImage**: `chmod +x Tenebraefy-*.AppImage && ./Tenebraefy-*.AppImage`
- **Windows 11 Installer**: Run `Tenebraefy-*-windows-x86_64-setup.exe`
- **Windows 11 Portable**: Extract `Tenebraefy-*-windows-x86_64-portable.zip` and run `tenebraefy.exe`

## Building from source

### Requirements

- Spotify **Premium** (required by librespot for playback)
- Go 1.25+ and a C++17 compiler
- Qt 6 (Core, Gui, Widgets) and KDE Frameworks 6 (`kcoreaddons`, `kiconthemes`, `kcolorscheme`, `kconfig`, `kconfigwidgets`, `knotifications`, `kstatusnotifieritem`, `kwidgetsaddons`, `kxmlgui`, `kdbusaddons`, `kcrash`)
- `alsa-lib`, `flac`, `libogg`, `libvorbis`, `mpg123` development files
- PulseAudio or PipeWire with `pipewire-pulse` at runtime

On Arch Linux:

```sh
sudo pacman -S go gcc pkgconf qt6-base kcoreaddons kiconthemes kcolorscheme kconfig kconfigwidgets knotifications kstatusnotifieritem kwidgetsaddons kxmlgui kdbusaddons kcrash alsa-lib flac libogg libvorbis mpg123
```

On Windows 11 (MSYS2 **UCRT64** shell):

```sh
pacman -S --needed mingw-w64-ucrt-x86_64-toolchain mingw-w64-ucrt-x86_64-pkgconf mingw-w64-ucrt-x86_64-qt6-base mingw-w64-ucrt-x86_64-libogg mingw-w64-ucrt-x86_64-libvorbis mingw-w64-ucrt-x86_64-flac mingw-w64-ucrt-x86_64-mpg123
pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/package-windows.ps1
```

### Build and run

```sh
go build -ldflags "-s -w" -o tenebraefy ./cmd/tenebraefy
./tenebraefy        # -v for debug logs, -vv for trace logs
```

The first build compiles the Qt bindings and takes a few minutes; later builds are fast.

### Install for your user (launcher entry + icons)

```sh
scripts/install-user.sh              # binary to ~/.local/bin, icons + .desktop entry to ~/.local/share
scripts/install-user.sh --uninstall
```

### Packaging scripts

Each package format can also be built locally into `dist/`:

- **Arch Linux**: `scripts/package-arch.sh` (uses `packaging/arch/PKGBUILD`)
- **Fedora RPM**: `scripts/package-fedora.sh` (uses `packaging/rpm/tenebraefy.spec`)
- **Debian / Ubuntu DEB**: `scripts/package-deb.sh [distro]` (auto-detects distro tag from `/etc/os-release`)
- **AppImage**: `scripts/package-appimage.sh`
- **Windows 11 Portable ZIP & Installer**: `scripts/package-windows.ps1` (from MSYS2 UCRT64; uses `packaging/windows/tenebraefy.rc`, `tenebraefy.manifest`, and `tenebraefy.iss`)
- **Third-party notices**: `python3 scripts/third_party_notices.py` (regenerates `THIRD-PARTY-NOTICES.md`)

The icon is drawn in `assets/tenebraefy.svg`; after changing it, run `go generate ./assets` (needs `rsvg-convert`) to re-render the PNGs embedded in the binary.

## Configuration & cache

On first run, your browser opens a Spotify pairing page and the app shows the same link with a code. Approve it there, and the library loads.

- Credentials: `~/.config/tenebraefy/state.json` on Linux, `%AppData%\tenebraefy\state.json` on Windows (cleared via **Log out**)
- Settings: `~/.config/tenebraefy/settings.json` (or `%AppData%\tenebraefy\settings.json`)
- Library, profile, recent tracks & playback session cache: `~/.cache/tenebraefy/library/` (or `%LocalAppData%\tenebraefy\library\`)
- Encrypted audio cache: `~/.cache/tenebraefy/audio/` (or `%LocalAppData%\tenebraefy\audio\`, up to 1 GB)

## Layout

| Path | Purpose |
| --- | --- |
| `cmd/tenebraefy` | Entry point |
| `internal/engine` | Runs the go-librespot daemon in-process and talks to it over channels |
| `internal/fsutil` | Cross-platform atomic file replacement (with Windows contention retries) |
| `internal/kf6` | Native KDE Frameworks 6 bridge on Linux and pure Qt 6 platform layer on Windows 11 |
| `internal/library` | Local disk cache for playlists, tracks, profile, recently played, and playback session |
| `internal/lyrics` | LRCLIB synced/plain lyrics fallback client and LRC parser |
| `internal/model` | Shared track, album, artist, playlist, and queue types |
| `internal/settings` | Persistent user preferences |
| `internal/ui` | Qt 6 / KF6 window, Home, Search, Album/Artist pages, Lyrics, and Playing Now dock |
| `internal/webapi` | Fallback Spotify Web API client |
| `assets` | Application SVG/PNG icons, embedded in the binary |
| `scripts` | User install/uninstall, distro packaging, and third-party notice scripts |
| `packaging` | Desktop entry, Arch `PKGBUILD`, and Fedora `.spec` |
| `third_party/go-librespot` | Patched go-librespot v0.10.8 |

## Credits & Third-Party Libraries

Tenebraefy is built on top of several excellent open-source projects, libraries, and services:

### Core Go Modules
| Project | Purpose | License |
| --- | --- | --- |
| [go-librespot](https://github.com/devgianlu/go-librespot) (`v0.10.8`, patched in `third_party/`) | In-process Spotify Connect engine, audio streaming, MPRIS2, and internal Spotify protocols | GPL-3.0 |
| [MIQT](https://github.com/mappu/miqt) | Go bindings for Qt 6 Widgets | MIT |
| [golang.org/x/sync](https://pkg.go.dev/golang.org/x/sync) | `singleflight` and `errgroup` concurrency primitives | BSD-3-Clause |

Notable transitive Go libraries used via `go-librespot` include [godbus/dbus](https://github.com/godbus/dbus) (BSD-2-Clause), [jfreymuth/pulse](https://github.com/jfreymuth/pulse) (MIT), [xlab/vorbis-go](https://github.com/xlab/vorbis-go) (MIT), [coder/websocket](https://github.com/coder/websocket) (ISC), [grandcat/zeroconf](https://github.com/grandcat/zeroconf) (MIT), [google.golang.org/protobuf](https://protobuf.dev/) (BSD-3-Clause), [devgianlu/shannon](https://github.com/devgianlu/shannon) (Apache-2.0), [cenkalti/backoff](https://github.com/cenkalti/backoff) (MIT), [rs/cors](https://github.com/rs/cors) (MIT), and [sirupsen/logrus](https://github.com/sirupsen/logrus) (MIT).

### Native Libraries, Services & Packaging Tools
| Project | Purpose | License |
| --- | --- | --- |
| [Qt 6](https://www.qt.io/) | Cross-platform GUI toolkit (`Qt6Core`, `Qt6Gui`, `Qt6Widgets`) | LGPL-3.0 / GPL-3.0 |
| [KDE Frameworks 6 (KF6)](https://api.kde.org/frameworks/) | Native Plasma integration (`KCoreAddons`, `KIconThemes`, `KColorScheme`, `KConfig`, `KConfigWidgets`, `KNotifications`, `KStatusNotifierItem`, `KWidgetsAddons`, `KXmlGui`, `KDBusAddons`, `KCrash`) | LGPL-2.1+ / LGPL-3.0 |
| [ALSA (`alsa-lib`)](https://www.alsa-project.org/) | Linux audio driver support | LGPL-2.1+ |
| [FLAC (`libFLAC`)](https://xiph.org/flac/) | FLAC audio decoding | BSD-3-Clause |
| [libogg & libvorbis](https://xiph.org/vorbis/) | Ogg Vorbis audio decoding | BSD-3-Clause |
| [mpg123 (`libmpg123`)](https://www.mpg123.de/) | MP3 audio decoding | LGPL-2.1 |
| [LRCLIB](https://lrclib.net/) | Open synced and plain lyrics fallback API | MIT |
| [linuxdeploy](https://github.com/linuxdeploy/linuxdeploy) & [linuxdeploy-plugin-qt](https://github.com/linuxdeploy/linuxdeploy-plugin-qt) | AppImage bundling and packaging | MIT |

## License

Tenebraefy is licensed under the **GNU General Public License v3.0 or later (`GPL-3.0-or-later`)** — see [LICENSE](LICENSE) for the full text.

`GPL-3.0-or-later` is required for compatibility with [go-librespot](https://github.com/devgianlu/go-librespot) (GPL-3.0), which is compiled and linked in-process, and is compatible with all other dependencies (Qt 6, KDE Frameworks 6, MPL-2.0, MIT, BSD, ISC, and Apache-2.0).

*Spotify is a registered trademark of Spotify AB. Tenebraefy is an independent project and is not affiliated with or endorsed by Spotify.*
