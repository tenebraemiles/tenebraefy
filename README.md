<p align="center">
  <img src="assets/tenebraefy.svg" alt="Tenebraefy icon" width="128" height="128">
</p>

<h1 align="center">Tenebraefy</h1>

<p align="center">
  A native KDE Frameworks 6 / Qt 6 Spotify client written in Go.
</p>

> [!NOTE]
> This project is **vibe coded** and created for study and experimentation — it is not intended for daily usage.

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
- Native **KDE Frameworks 6** integration: Breeze style & icon theme, live Color Scheme switcher, `KStatusNotifierItem` Plasma tray (click to toggle, middle-click play/pause, wheel to adjust volume), `KNotification` track alerts, `KMessageWidget` inline banners, `KDBusService` single-instance activation, `KAboutApplicationDialog`, and `KCrash`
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

Prebuilt packages for **Arch Linux**, **AppImage**, **Fedora (RPM)**, and **Debian / Ubuntu (DEB)** are available on the [Releases](https://github.com/tenebraemiles/tenebraefy/releases) page:

- **Arch Linux**: `sudo pacman -U tenebraefy-*.pkg.tar.zst`
- **Fedora**: `sudo dnf install ./tenebraefy-*.rpm`
- **Debian / Ubuntu**: `sudo apt install ./tenebraefy_*.deb`
- **AppImage**: `chmod +x Tenebraefy-*.AppImage && ./Tenebraefy-*.AppImage`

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

### Build and run

```sh
go build -ldflags "-s -w" -o tenebraefy ./cmd/tenebraefy
./tenebraefy        # -v for debug logs, -vv for trace logs
```

The first build compiles the Qt bindings and takes a few minutes; later builds are fast.

To add Tenebraefy to your application launcher with its icon:

```sh
install -Dm755 tenebraefy ~/.local/bin/tenebraefy
install -Dm644 assets/tenebraefy.svg ~/.local/share/icons/hicolor/scalable/apps/tenebraefy.svg
install -Dm644 packaging/tenebraefy.desktop ~/.local/share/applications/tenebraefy.desktop
```

`~/.local/bin` must be on your `PATH`. The icon is drawn in `assets/tenebraefy.svg`; after changing it, run `go generate ./assets` (needs `rsvg-convert`) to re-render the PNGs embedded in the binary.

## Configuration & cache

On first run, your browser opens a Spotify pairing page and the app shows the same link with a code. Approve it there, and the library loads.

- Credentials: `~/.config/tenebraefy/state.json` (mode `0600`, cleared via **Log out**)
- Settings: `~/.config/tenebraefy/settings.json`
- Library, profile, recent tracks & playback session cache: `~/.cache/tenebraefy/library/`
- Encrypted audio cache: `~/.cache/tenebraefy/audio/` (up to 1 GB)

## Layout

| Path | Purpose |
| --- | --- |
| `cmd/tenebraefy` | Entry point |
| `internal/engine` | Runs the go-librespot daemon in-process and talks to it over channels |
| `internal/kf6` | Native KDE Frameworks 6 CGO bridge |
| `internal/library` | Local disk cache for playlists, tracks, profile, recently played, and playback session |
| `internal/lyrics` | LRCLIB synced/plain lyrics fallback client and LRC parser |
| `internal/model` | Shared track, album, artist, playlist, and queue types |
| `internal/settings` | Persistent user preferences |
| `internal/ui` | Qt 6 / KF6 window, Home, Search, Album/Artist pages, Lyrics, and Playing Now dock |
| `internal/webapi` | Fallback Spotify Web API client |
| `assets` | Application SVG/PNG icons, embedded in the binary |
| `packaging` | Desktop entry and distro packaging definitions (Arch, RPM, DEB, AppImage) |
| `third_party/go-librespot` | Patched go-librespot v0.10.8 |
