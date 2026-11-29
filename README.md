# tenebraefy
Just another Spotify client written in Go, with a Qt 6 interface.

Playback runs in-process through [go-librespot](https://github.com/devgianlu/go-librespot),
patched under `third_party/` (see [third_party/README.md](third_party/README.md)),
and the interface uses the [MIQT](https://github.com/mappu/miqt) Qt bindings.

## Features

- Log in with a pairing code; the login is remembered
- Browse Liked Songs and your playlists, and search for tracks
- Play/pause, previous/next, seek, volume, and cover art
- Play a playlist with the play button or by double-clicking it in the
  sidebar, shuffled when Shuffle is on; shuffle can be turned on before
  anything plays
- Repeat: click once to repeat the song, again for the playlist, a third time
  to turn it off
- Shuffle, and a Playing Now panel listing what plays next in the actual
  play order; double-click a track there to jump to it
- The middle panel switches between the song list (Ctrl+1), the playing
  song's album cover (Ctrl+2) and its lyrics (Ctrl+3), synced line by line
  when Spotify has timings, with the buttons below it
- Stream quality setting (96, 160 or 320 kbps) under **Settings** (Ctrl+,)
- Optional minimizing to the system tray, also under **Settings**; the tray
  icon brings the window back and its menu controls playback
- Shows up as a Spotify Connect device, so the official apps can control it

The commands (Settings, Playing Now, the panel views, Reconnect, Log out and Exit) are
in the menu that opens from your profile picture at the top left.

## Requirements

- Spotify **Premium** (required by librespot for playback)
- Go 1.25+ and a C++ compiler
- Qt 6 (Core, Gui, Widgets) development files
- `alsa-lib`, `flac`, `libogg`, `libvorbis` development files
- PulseAudio or PipeWire with `pipewire-pulse` at runtime

On Arch Linux:

```sh
pacman -S go gcc pkgconf qt6-base alsa-lib flac libogg libvorbis
```

## Build and run

```sh
go build -ldflags "-s -w" -o tenebraefy ./cmd/tenebraefy
./tenebraefy        # -v for debug logs, -vv for trace logs
```

The first build compiles the Qt bindings and takes a few minutes; later
builds are fast.

To add tenebraefy to your application launcher, with its icon:

```sh
install -Dm755 tenebraefy ~/.local/bin/tenebraefy
install -Dm644 assets/tenebraefy.svg ~/.local/share/icons/hicolor/scalable/apps/tenebraefy.svg
install -Dm644 packaging/tenebraefy.desktop ~/.local/share/applications/tenebraefy.desktop
```

`~/.local/bin` must be on your `PATH`. The icon is drawn in
`assets/tenebraefy.svg`; after changing it, run `go generate ./assets` (needs
`rsvg-convert`) to re-render the PNGs embedded in the binary.

On first run, your browser opens a Spotify pairing page and the app shows the
same link with a code. Approve it there, and the library loads. The
credentials are stored in `~/.config/tenebraefy/state.json` (mode 0600), and
your settings in `~/.config/tenebraefy/settings.json`. Use
**Log out** to forget them. Encrypted audio is cached in
`~/.cache/tenebraefy/audio` (up to 1 GB).

## Layout

| Path | Purpose |
| --- | --- |
| `cmd/tenebraefy` | Entry point |
| `internal/engine` | Runs the go-librespot daemon in-process and talks to it over channels |
| `internal/webapi` | Spotify Web API client for search, using the session's token |
| `internal/ui` | Qt Widgets window, library view, now-playing bar, and Playing Now panel |
| `assets` | Application icon, embedded in the binary |
| `packaging` | Desktop entry |
| `internal/model` | Track and playlist types shared by the packages |
| `internal/settings` | User preferences |
| `third_party/go-librespot` | Patched go-librespot |
