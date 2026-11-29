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

	widget  *qt.QWidget
	cover   *qt.QLabel
	title   *qt.QLabel
	artist  *qt.QLabel
	shuffle *qt.QToolButton
	// repeat cycles through repeating the track, the playlist and nothing.
	repeat *qt.QToolButton
	prev   *qt.QToolButton
	play   *qt.QToolButton
	next   *qt.QToolButton
	// queue shows and hides the Playing Now panel; the window gives it the
	// panel's toggle action.
	queue *qt.QToolButton
	// songs, coverView and lyrics switch the middle panel between the song
	// list, the album cover and the lyrics; the window gives them its view
	// actions.
	songs     *qt.QToolButton
	coverView *qt.QToolButton
	lyrics    *qt.QToolButton
	// trackInfo holds the cover and title at the left. The window sets its
	// width so that the view buttons line up with the middle panel.
	trackInfo *qt.QWidget
	layout    *qt.QHBoxLayout
	position  *qt.QSlider
	elapsed   *qt.QLabel
	duration  *qt.QLabel
	volume    *qt.QSlider

	playIcon, pauseIcon *qt.QIcon
	// repeatIcon and repeatOneIcon are nil when the icon theme lacks them.
	repeatIcon, repeatOneIcon *qt.QIcon

	// repeatTrack and repeatContext are the engine's repeat flags.
	repeatTrack, repeatContext bool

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
	np.play = qt.NewQToolButton2()
	np.play.SetIcon(icon(qt.QStyle__SP_MediaPlay))
	np.play.SetIconSize(qt.NewQSize2(24, 24))
	np.play.SetToolTip("Play/Pause")
	np.play.SetAutoRaise(true)
	np.play.OnClicked(w.playPause)
	np.next = button(qt.QStyle__SP_MediaSkipForward, "Next", (*engine.Engine).Next)

	np.shuffle = qt.NewQToolButton2()
	setThemeIcon(np.shuffle, "media-playlist-shuffle", "Shuffle")
	np.shuffle.SetIconSize(qt.NewQSize2(20, 20))
	np.shuffle.SetToolTip("Shuffle")
	np.shuffle.SetCheckable(true)
	np.shuffle.SetAutoRaise(true)
	// Clicked rather than toggled: it fires only for the user, not when the
	// button follows a change made elsewhere.
	np.shuffle.OnClicked(func() { w.setShuffle(np.shuffle.IsChecked()) })

	themeIcon := func(name string) *qt.QIcon {
		if icon := qt.QIcon_FromTheme(name); !icon.IsNull() {
			return icon
		}
		return nil
	}
	np.repeatIcon = themeIcon("media-playlist-repeat")
	np.repeatOneIcon = themeIcon("media-playlist-repeat-song")
	np.repeat = qt.NewQToolButton2()
	np.repeat.SetIconSize(qt.NewQSize2(20, 20))
	np.repeat.SetCheckable(true)
	np.repeat.SetAutoRaise(true)
	np.repeat.OnClicked(func() {
		// Off, then the track, then the playlist, then off again.
		next := map[engine.RepeatMode]engine.RepeatMode{
			engine.RepeatOff:     engine.RepeatTrack,
			engine.RepeatTrack:   engine.RepeatContext,
			engine.RepeatContext: engine.RepeatOff,
		}[np.repeatMode()]
		np.setRepeat(next == engine.RepeatTrack, next == engine.RepeatContext)
		w.setRepeat(next)
	})

	np.songs = qt.NewQToolButton2()
	np.coverView = qt.NewQToolButton2()
	np.lyrics = qt.NewQToolButton2()
	np.queue = qt.NewQToolButton2()
	for _, b := range []*qt.QToolButton{np.songs, np.coverView, np.lyrics, np.queue} {
		b.SetAutoRaise(true)
	}

	// The view buttons open the row, under the left edge of the middle
	// panel, shuffle sits beside the transport buttons and Playing Now ends
	// the row. Both sides get the same stretch, so play stays centred
	// whatever their sizes.
	left := qt.NewQWidget2()
	leftLayout := qt.NewQHBoxLayout2()
	leftLayout.SetContentsMargins(0, 0, 0, 0)
	leftLayout.AddWidget(np.songs.QWidget)
	leftLayout.AddWidget(np.coverView.QWidget)
	leftLayout.AddWidget(np.lyrics.QWidget)
	leftLayout.AddStretch()
	leftLayout.AddWidget(np.shuffle.QWidget)
	left.SetLayout(leftLayout.QLayout)
	right := qt.NewQWidget2()
	rightLayout := qt.NewQHBoxLayout2()
	rightLayout.SetContentsMargins(0, 0, 0, 0)
	// Repeat mirrors shuffle on the other side of the transport buttons;
	// Playing Now sits at the far right, above the volume.
	rightLayout.AddWidget(np.repeat.QWidget)
	rightLayout.AddStretch()
	rightLayout.AddWidget(np.queue.QWidget)
	right.SetLayout(rightLayout.QLayout)

	buttons := qt.NewQHBoxLayout2()
	buttons.AddWidget2(left, 1)
	buttons.AddSpacing(8)
	buttons.AddWidget(np.prev.QWidget)
	buttons.AddWidget(np.play.QWidget)
	buttons.AddWidget(np.next.QWidget)
	buttons.AddSpacing(8)
	buttons.AddWidget2(right, 1)

	np.position = qt.NewQSlider3(qt.Horizontal)
	np.position.SetMinimumWidth(240)
	np.position.OnSliderMoved(func(value int) { np.elapsed.SetText(formatDuration(value)) })
	np.position.OnSliderReleased(func() {
		pos := int64(np.position.Value())
		np.setPosition(pos)
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.Seek(ctx, pos) })
	})
	np.elapsed = qt.NewQLabel3(formatDuration(0))
	np.duration = qt.NewQLabel3(formatDuration(0))

	volumeIcon := qt.NewQLabel2()
	volumeIcon.SetPixmap(icon(qt.QStyle__SP_MediaVolume).PixmapWithExtent(16))
	np.volume = qt.NewQSlider3(qt.Horizontal)
	np.volume.SetRange(0, 100)
	np.volume.SetFixedWidth(110)
	np.volume.SetToolTip("Volume")
	np.volume.OnValueChanged(func(value int) {
		if np.settingVolume {
			return
		}
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.SetVolume(ctx, value) })
	})

	progress := qt.NewQHBoxLayout2()
	progress.AddWidget(np.elapsed.QWidget)
	progress.AddWidget2(np.position.QWidget, 1)
	progress.AddWidget(np.duration.QWidget)
	progress.AddSpacing(16)
	progress.AddWidget(volumeIcon.QWidget)
	progress.AddWidget(np.volume.QWidget)

	controls := qt.NewQVBoxLayout2()
	controls.AddLayout(buttons.QLayout)
	controls.AddLayout(progress.QLayout)

	// The track info keeps a fixed width so that the controls do not move
	// as titles of different lengths come and go.
	np.trackInfo = qt.NewQWidget2()
	trackLayout := qt.NewQHBoxLayout2()
	trackLayout.SetContentsMargins(0, 0, 0, 0)
	trackLayout.AddWidget(np.cover.QWidget)
	trackLayout.AddLayout2(info.QLayout, 1)
	np.trackInfo.SetLayout(trackLayout.QLayout)
	np.trackInfo.SetFixedWidth(240)
	for _, l := range []*qt.QLabel{np.title, np.artist} {
		// Long titles are shortened rather than widening the column.
		l.SetMinimumWidth(1)
		l.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
		l.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
			super(event)
			setElidedText(l, l.ToolTip())
		})
	}

	np.layout = qt.NewQHBoxLayout2()
	np.layout.AddWidget(np.trackInfo)
	np.layout.AddLayout2(controls.QLayout, 1)
	np.widget.SetLayout(np.layout.QLayout)
	np.widget.SetSizePolicy2(qt.QSizePolicy__Preferred, qt.QSizePolicy__Maximum)

	timer := qt.NewQTimer2(np.widget.QObject)
	timer.OnTimeout(np.tick)
	timer.Start(500)

	np.clear()
	np.setRepeat(false, false)
	return np
}

func (np *nowPlaying) clear() {
	np.track = model.Track{}
	np.playing = false
	setElidedText(np.title, "Nothing playing")
	setElidedText(np.artist, "")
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
	case daemon.ApiEventDataShuffleContext:
		np.shuffle.SetChecked(data.Value)
	case daemon.ApiEventDataRepeatTrack:
		np.setRepeat(data.Value, np.repeatContext)
	case daemon.ApiEventDataRepeatContext:
		np.setRepeat(np.repeatTrack, data.Value)
	}
}

func (np *nowPlaying) applyStatus(status *daemon.ApiStatus) {
	np.shuffle.SetChecked(status.ShuffleContext)
	np.setRepeat(status.RepeatTrack, status.RepeatContext)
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

	setElidedText(np.title, track.Name)
	setElidedText(np.artist, track.ArtistNames())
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

func (np *nowPlaying) repeatMode() engine.RepeatMode {
	return engine.RepeatModeOf(np.repeatTrack, np.repeatContext)
}

// setRepeat shows the engine's repeat flags on the repeat button, which is
// pressed while anything repeats.
func (np *nowPlaying) setRepeat(track, context bool) {
	np.repeatTrack, np.repeatContext = track, context

	mode := np.repeatMode()
	np.repeat.SetChecked(mode != engine.RepeatOff)
	icon, text, tip := np.repeatIcon, "Repeat", "Repeat: off. Click to repeat the song."
	switch mode {
	case engine.RepeatTrack:
		icon, text, tip = np.repeatOneIcon, "Repeat 1", "Repeat: this song. Click to repeat the playlist."
	case engine.RepeatContext:
		tip = "Repeat: this playlist. Click to turn repeat off."
	}
	if icon != nil {
		np.repeat.SetIcon(icon)
		np.repeat.SetText("")
	} else {
		np.repeat.SetIcon(qt.NewQIcon())
		np.repeat.SetText(text)
	}
	np.repeat.SetToolTip(tip)
}

// setElidedText shows text in l, shortened with "…" to fit its width. The
// full text is kept in the tooltip, from which it is fitted again when l is
// resized.
func setElidedText(l *qt.QLabel, text string) {
	l.SetToolTip(text)
	l.SetText(l.FontMetrics().ElidedText(text, qt.ElideRight, l.Width()))
}

// setThemeIcon gives b the icon theme's icon called name, or the text
// fallback when the theme has none.
func setThemeIcon(b *qt.QToolButton, name, fallback string) {
	if icon := qt.QIcon_FromTheme(name); !icon.IsNull() {
		b.SetIcon(icon)
	} else {
		b.SetText(fallback)
	}
}

func formatDuration(ms int) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
