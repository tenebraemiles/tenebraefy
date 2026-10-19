package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const coverSize = 64

// nowPlaying is the bar at the bottom of the window: the current track, the
// transport controls and the volume.
type nowPlaying struct {
	w *Window

	widget   *qt.QWidget
	cover    *qt.QLabel
	title    *qt.QLabel
	artist   *qt.QLabel
	prev     *qt.QToolButton
	play     *qt.QToolButton
	next     *qt.QToolButton
	position *qt.QSlider
	elapsed  *qt.QLabel
	duration *qt.QLabel
	volume   *qt.QSlider

	playIcon, pauseIcon *qt.QIcon

	track    model.Track
	playing  bool
	posMs    int64
	posSince time.Time

	// settingVolume is set while the volume slider is moved programmatically,
	// so that the change is not sent back to the engine.
	settingVolume bool
}

func newNowPlaying(w *Window) *nowPlaying {
	np := &nowPlaying{w: w, widget: qt.NewQWidget2()}

	style := qt.QApplication_Style()
	icon := func(p qt.QStyle__StandardPixmap) *qt.QIcon { return style.StandardIcon(p, nil, nil) }
	np.playIcon = icon(qt.QStyle__SP_MediaPlay)
	np.pauseIcon = icon(qt.QStyle__SP_MediaPause)

	np.cover = qt.NewQLabel2()
	np.cover.SetFixedSize2(coverSize, coverSize)
	np.cover.SetScaledContents(true)

	np.title = qt.NewQLabel2()
	np.title.SetStyleSheet("font-weight: bold;")
	np.artist = qt.NewQLabel2()
	for _, l := range []*qt.QLabel{np.title, np.artist} {
		l.SetMaximumWidth(320)
		l.SetTextInteractionFlags(qt.TextSelectableByMouse)
	}
	info := qt.NewQVBoxLayout2()
	info.AddStretch()
	info.AddWidget(np.title.QWidget)
	info.AddWidget(np.artist.QWidget)
	info.AddStretch()

	button := func(p qt.QStyle__StandardPixmap, tip string, action func(*engine.Engine, context.Context) error) *qt.QToolButton {
		b := qt.NewQToolButton2()
		b.SetIcon(icon(p))
		b.SetIconSize(qt.NewQSize2(24, 24))
		b.SetToolTip(tip)
		b.SetAutoRaise(true)
		b.OnClicked(func() { w.command(action) })
		return b
	}
	np.prev = button(qt.QStyle__SP_MediaSkipBackward, "Previous", (*engine.Engine).Prev)
	np.play = button(qt.QStyle__SP_MediaPlay, "Play/Pause", (*engine.Engine).PlayPause)
	np.next = button(qt.QStyle__SP_MediaSkipForward, "Next", (*engine.Engine).Next)
	buttons := qt.NewQHBoxLayout2()
	buttons.AddStretch()
	buttons.AddWidget(np.prev.QWidget)
	buttons.AddWidget(np.play.QWidget)
	buttons.AddWidget(np.next.QWidget)
	buttons.AddStretch()

	np.position = qt.NewQSlider3(qt.Horizontal)
	np.position.SetMinimumWidth(320)
	np.position.OnSliderMoved(func(value int) { np.elapsed.SetText(formatDuration(value)) })
	np.position.OnSliderReleased(func() {
		pos := int64(np.position.Value())
		np.setPosition(pos)
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.Seek(ctx, pos) })
	})
	np.elapsed = qt.NewQLabel3(formatDuration(0))
	np.duration = qt.NewQLabel3(formatDuration(0))
	progress := qt.NewQHBoxLayout2()
	progress.AddWidget(np.elapsed.QWidget)
	progress.AddWidget(np.position.QWidget)
	progress.AddWidget(np.duration.QWidget)

	controls := qt.NewQVBoxLayout2()
	controls.AddLayout(buttons.QLayout)
	controls.AddLayout(progress.QLayout)

	volumeIcon := qt.NewQLabel2()
	volumeIcon.SetPixmap(icon(qt.QStyle__SP_MediaVolume).PixmapWithExtent(16))
	np.volume = qt.NewQSlider3(qt.Horizontal)
	np.volume.SetRange(0, 100)
	np.volume.SetFixedWidth(120)
	np.volume.OnValueChanged(func(value int) {
		if np.settingVolume {
			return
		}
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.SetVolume(ctx, value) })
	})

	layout := qt.NewQHBoxLayout2()
	layout.AddWidget(np.cover.QWidget)
	layout.AddLayout(info.QLayout)
	layout.AddStretch()
	layout.AddLayout(controls.QLayout)
	layout.AddStretch()
	layout.AddWidget(volumeIcon.QWidget)
	layout.AddWidget(np.volume.QWidget)
	np.widget.SetLayout(layout.QLayout)
	np.widget.SetSizePolicy2(qt.QSizePolicy__Preferred, qt.QSizePolicy__Maximum)

	timer := qt.NewQTimer2(np.widget.QObject)
	timer.OnTimeout(np.tick)
	timer.Start(500)

	np.clear()
	return np
}

func (np *nowPlaying) clear() {
	np.track = model.Track{}
	np.playing = false
	np.title.SetText("Nothing playing")
	np.artist.SetText("")
	np.cover.Clear()
	np.position.SetRange(0, 0)
	np.duration.SetText(formatDuration(0))
	np.setPosition(0)
	np.updatePlayIcon()
}

func (np *nowPlaying) handleEvent(ev *daemon.ApiEvent) {
	switch data := ev.Data.(type) {
	case daemon.ApiEventDataMetadata:
		track := daemon.ApiTrack(data)
		np.setTrack(engine.TrackFromApi(&track))
		np.setPosition(data.Position)
	case daemon.ApiEventDataPlaying:
		np.setPlaying(true)
	case daemon.ApiEventDataPaused, daemon.ApiEventDataNotPlaying:
		np.setPlaying(false)
	case daemon.ApiEventDataStopped:
		np.clear()
	case daemon.ApiEventDataSeek:
		np.setPosition(int64(data.Position))
	case daemon.ApiEventDataVolume:
		if data.Max > 0 {
			np.setVolume(int(data.Value * 100 / data.Max))
		}
	}
}

func (np *nowPlaying) applyStatus(status *daemon.ApiStatus) {
	if status.VolumeSteps > 0 {
		np.setVolume(int(status.Volume * 100 / status.VolumeSteps))
	}
	if status.Track == nil {
		return
	}
	np.setTrack(engine.TrackFromApi(status.Track))
	np.setPosition(status.Track.Position)
	np.setPlaying(!status.Stopped && !status.Paused)
}

func (np *nowPlaying) setTrack(track model.Track) {
	if track.CoverURL != np.track.CoverURL {
		np.cover.Clear()
		if track.CoverURL != "" {
			np.loadCover(track.CoverURL)
		}
	}
	np.track = track

	np.title.SetText(track.Name)
	np.title.SetToolTip(track.Name)
	np.artist.SetText(track.ArtistNames())
	np.artist.SetToolTip(track.ArtistNames())
	np.position.SetRange(0, track.DurationMs)
	np.duration.SetText(formatDuration(track.DurationMs))
}

func (np *nowPlaying) loadCover(url string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		data, err := np.w.covers.get(ctx, url)
		if err != nil {
			np.w.log.Warn("loading cover", "url", url, "error", err)
			return
		}

		mainthread.Start(func() {
			if np.track.CoverURL != url {
				return
			}
			pixmap := qt.NewQPixmap()
			if pixmap.LoadFromDataWithData(data) {
				np.cover.SetPixmap(pixmap)
			}
		})
	}()
}

func (np *nowPlaying) setPlaying(playing bool) {
	// Fold the time played so far into the position before changing state.
	np.setPosition(np.currentPosition())
	np.playing = playing
	np.updatePlayIcon()
}

func (np *nowPlaying) updatePlayIcon() {
	if np.playing {
		np.play.SetIcon(np.pauseIcon)
	} else {
		np.play.SetIcon(np.playIcon)
	}
}

func (np *nowPlaying) setPosition(ms int64) {
	np.posMs = ms
	np.posSince = time.Now()
	np.showPosition(ms)
}

func (np *nowPlaying) currentPosition() int64 {
	pos := np.posMs
	if np.playing {
		pos += time.Since(np.posSince).Milliseconds()
	}
	if np.track.DurationMs > 0 {
		pos = min(pos, int64(np.track.DurationMs))
	}
	return pos
}

func (np *nowPlaying) showPosition(ms int64) {
	if np.position.IsSliderDown() {
		return
	}
	np.position.SetValue(int(ms))
	np.elapsed.SetText(formatDuration(int(ms)))
}

func (np *nowPlaying) tick() {
	if np.playing {
		np.showPosition(np.currentPosition())
	}
}

func (np *nowPlaying) setVolume(volume int) {
	np.settingVolume = true
	np.volume.SetValue(volume)
	np.settingVolume = false
}

func formatDuration(ms int) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
