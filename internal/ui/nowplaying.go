package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/kf6"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const (
	coverSize          = 64
	volumeDebounceTime = 80 * time.Millisecond
)

// nowPlaying is the bar at the bottom of the window: the current track,
// like button, transport controls, view switches, Spotify Connect device
// picker, and volume.
type nowPlaying struct {
	w *Window

	widget  *qt.QWidget
	cover   *qt.QLabel
	title   *qt.QLabel
	artist  *qt.QLabel
	like    *qt.QToolButton
	shuffle *qt.QToolButton
	// repeat cycles through repeating the track, the playlist and nothing.
	repeat *qt.QToolButton
	prev   *qt.QToolButton
	play   *qt.QToolButton
	next   *qt.QToolButton
	// queue shows and hides the Playing Now panel; the window gives it the
	// panel's toggle action.
	queue *qt.QToolButton
	// devices opens a popup menu of available Spotify Connect devices.
	devices *qt.QToolButton
	// eq opens the 10-band audio equalizer dialog (highlighted while active).
	eq *qt.QToolButton
	// songs, coverView, lyrics, and visualizer switch the middle panel between
	// the song list, the album cover, the lyrics, and the live spectrum
	// visualizer; the window gives them its view actions.
	songs      *qt.QToolButton
	coverView  *qt.QToolButton
	lyrics     *qt.QToolButton
	visualizer *qt.QToolButton
	// trackInfo holds the cover, title, and like button at the left.
	trackInfo *qt.QWidget
	layout    *qt.QHBoxLayout
	position  *qt.QSlider
	elapsed   *qt.QLabel
	duration  *qt.QLabel
	muteBtn   *qt.QToolButton
	volume    *qt.QSlider
	timer     *qt.QTimer
	volTimer  *qt.QTimer

	playIcon, pauseIcon, emptyIcon      *qt.QIcon
	volumeIcon, mutedIcon               *qt.QIcon
	repeatIcon, repeatOneIcon           *qt.QIcon
	likedIcon, unlikedIcon              *qt.QIcon
	repeatTrack, repeatContext          bool
	track                               model.Track
	trackLiked                          bool
	likeGen                             int
	playing                             bool
	posMs                               int64
	posSince                            time.Time
	settingVolume                       bool
	pendingVolume                       int
	volumeDirty                         bool
	lastNonZeroVol                      int
	lastNotifiedURI                     string
}

func newNowPlaying(w *Window) *nowPlaying {
	np := &nowPlaying{w: w, widget: qt.NewQWidget2(), lastNonZeroVol: 100}

	np.emptyIcon = qt.NewQIcon()
	np.playIcon = uiIcon("media-playback-start")
	np.pauseIcon = uiIcon("media-playback-pause")
	np.volumeIcon = uiIcon("audio-volume-high")
	np.mutedIcon = uiIcon("audio-volume-muted")
	np.likedIcon = uiIcon("emblem-favorite")
	np.unlikedIcon = uiIcon("favorite")

	np.cover = qt.NewQLabel2()
	np.cover.SetFixedSize2(coverSize, coverSize)
	np.cover.SetAlignment(qt.AlignCenter)

	handCursor := qt.NewQCursor2(qt.PointingHandCursor)
	defer handCursor.Delete()

	np.title = qt.NewQLabel2()
	np.title.SetStyleSheet("font-weight: bold;")
	np.title.SetCursor(handCursor)
	np.title.OnMousePressEvent(func(super func(*qt.QMouseEvent), event *qt.QMouseEvent) {
		super(event)
		if event.Button() == qt.LeftButton && np.track.URI != "" {
			w.openTrackAlbum(np.track)
		}
	})

	np.artist = qt.NewQLabel2()
	np.artist.SetCursor(handCursor)
	np.artist.OnMousePressEvent(func(super func(*qt.QMouseEvent), event *qt.QMouseEvent) {
		super(event)
		if event.Button() == qt.LeftButton && np.track.URI != "" {
			w.openTrackArtist(np.track)
		}
	})

	info := qt.NewQVBoxLayout2()
	info.AddStretch()
	info.AddWidget(np.title.QWidget)
	info.AddWidget(np.artist.QWidget)
	info.AddStretch()

	iconSize24 := qt.NewQSize2(24, 24)
	defer iconSize24.Delete()
	iconSize20 := qt.NewQSize2(20, 20)
	defer iconSize20.Delete()
	iconSize18 := qt.NewQSize2(18, 18)
	defer iconSize18.Delete()

	np.like = qt.NewQToolButton2()
	np.like.SetIconSize(iconSize20)
	np.like.SetAutoRaise(true)
	np.like.SetEnabled(false)
	np.like.SetToolTip("Save to Liked Songs")
	np.like.OnClicked(np.toggleLike)

	button := func(iconName, fallback, tip string, action func(*engine.Engine, context.Context) error) *qt.QToolButton {
		b := qt.NewQToolButton2()
		setThemeIcon(b, iconName, fallback)
		b.SetIconSize(iconSize24)
		b.SetToolTip(tip)
		b.SetAutoRaise(true)
		b.OnClicked(func() { w.command(action) })
		return b
	}
	np.prev = button("media-skip-backward", "⏮", "Previous (Ctrl+Left)", (*engine.Engine).Prev)
	np.play = qt.NewQToolButton2()
	if np.playIcon != nil && !np.playIcon.IsNull() {
		np.play.SetIcon(np.playIcon)
	}
	np.play.SetIconSize(iconSize24)
	np.play.SetToolTip("Play/Pause (Space)")
	np.play.SetAutoRaise(true)
	np.play.OnClicked(w.playPause)
	np.next = button("media-skip-forward", "⏭", "Next (Ctrl+Right)", (*engine.Engine).Next)

	np.shuffle = qt.NewQToolButton2()
	setThemeIcon(np.shuffle, "media-playlist-shuffle", "Shuffle")
	np.shuffle.SetIconSize(iconSize20)
	np.shuffle.SetToolTip("Shuffle (Ctrl+S)")
	np.shuffle.SetCheckable(true)
	np.shuffle.SetAutoRaise(true)
	// Clicked rather than toggled: it fires only for the user, not when the
	// button follows a change made elsewhere.
	np.shuffle.OnClicked(func() { w.setShuffle(np.shuffle.IsChecked()) })

	np.repeatIcon = uiIcon("media-playlist-repeat")
	np.repeatOneIcon = uiIcon("media-playlist-repeat-song")
	np.repeat = qt.NewQToolButton2()
	np.repeat.SetIconSize(iconSize20)
	np.repeat.SetCheckable(true)
	np.repeat.SetAutoRaise(true)
	np.repeat.OnClicked(np.cycleRepeat)

	np.songs = qt.NewQToolButton2()
	np.coverView = qt.NewQToolButton2()
	np.lyrics = qt.NewQToolButton2()
	np.visualizer = qt.NewQToolButton2()
	np.devices = qt.NewQToolButton2()
	setThemeIcon(np.devices, "audio-speakers", "Devices")
	np.devices.SetIconSize(iconSize18)
	np.devices.SetToolTip("Spotify Connect devices")
	np.devices.OnClicked(w.showDevicesMenu)
	np.eq = qt.NewQToolButton2()
	setThemeIcon(np.eq, "view-media-equalizer", "EQ")
	np.eq.SetIconSize(iconSize18)
	np.eq.SetCheckable(true)
	np.eq.SetToolTip("Equalizer (Ctrl+E)")
	np.eq.OnClicked(func() {
		w.showEqualizer()
		// Keep checked state synced to whether EQ DSP is actually enabled.
		if w.eq != nil {
			np.eq.SetChecked(w.eq.isEnabled())
		}
	})
	np.queue = qt.NewQToolButton2()
	for _, b := range []*qt.QToolButton{np.songs, np.coverView, np.lyrics, np.visualizer, np.eq, np.devices, np.queue} {
		b.SetAutoRaise(true)
	}

	left := qt.NewQWidget2()
	leftLayout := qt.NewQHBoxLayout2()
	leftLayout.SetContentsMargins(0, 0, 0, 0)
	leftLayout.AddWidget(np.songs.QWidget)
	leftLayout.AddWidget(np.coverView.QWidget)
	leftLayout.AddWidget(np.lyrics.QWidget)
	leftLayout.AddWidget(np.visualizer.QWidget)
	leftLayout.AddStretch()
	leftLayout.AddWidget(np.shuffle.QWidget)
	left.SetLayout(leftLayout.QLayout)

	right := qt.NewQWidget2()
	rightLayout := qt.NewQHBoxLayout2()
	rightLayout.SetContentsMargins(0, 0, 0, 0)
	rightLayout.AddWidget(np.repeat.QWidget)
	rightLayout.AddStretch()
	rightLayout.AddWidget(np.eq.QWidget)
	rightLayout.AddWidget(np.devices.QWidget)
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
		np.seekTo(int64(np.position.Value()))
	})
	np.position.OnActionTriggered(func(action int) {
		if action == int(qt.QAbstractSlider__SliderNoAction) || np.position.IsSliderDown() {
			return
		}
		np.seekTo(int64(np.position.SliderPosition()))
	})
	np.elapsed = qt.NewQLabel3(formatDuration(0))
	np.duration = qt.NewQLabel3(formatDuration(0))

	np.volTimer = qt.NewQTimer2(np.widget.QObject)
	np.volTimer.SetSingleShot(true)
	np.volTimer.OnTimeout(np.flushVolume)

	np.muteBtn = qt.NewQToolButton2()
	if np.volumeIcon != nil && !np.volumeIcon.IsNull() {
		np.muteBtn.SetIcon(np.volumeIcon)
	}
	np.muteBtn.SetIconSize(iconSize18)
	np.muteBtn.SetAutoRaise(true)
	np.muteBtn.SetToolTip("Mute / Unmute")
	np.muteBtn.OnClicked(np.toggleMute)

	np.volume = qt.NewQSlider3(qt.Horizontal)
	np.volume.SetRange(0, 100)
	np.volume.SetFixedWidth(110)
	np.volume.SetToolTip("Volume (Ctrl+Up / Ctrl+Down)")
	np.volume.OnValueChanged(func(value int) {
		np.updateVolumeIcon(value)
		if value > 0 {
			np.lastNonZeroVol = value
		}
		if np.settingVolume {
			return
		}
		np.pendingVolume = value
		np.volumeDirty = true
		np.volTimer.Start(int(volumeDebounceTime.Milliseconds()))
	})
	np.volume.OnSliderReleased(np.flushVolume)

	progress := qt.NewQHBoxLayout2()
	progress.AddWidget(np.elapsed.QWidget)
	progress.AddWidget2(np.position.QWidget, 1)
	progress.AddWidget(np.duration.QWidget)
	progress.AddSpacing(12)
	progress.AddWidget(np.muteBtn.QWidget)
	progress.AddWidget(np.volume.QWidget)

	controls := qt.NewQVBoxLayout2()
	controls.AddLayout(buttons.QLayout)
	controls.AddLayout(progress.QLayout)

	np.trackInfo = qt.NewQWidget2()
	trackLayout := qt.NewQHBoxLayout2()
	trackLayout.SetContentsMargins(0, 0, 0, 0)
	trackLayout.AddWidget(np.cover.QWidget)
	trackLayout.AddLayout2(info.QLayout, 1)
	trackLayout.AddWidget(np.like.QWidget)
	np.trackInfo.SetLayout(trackLayout.QLayout)
	np.trackInfo.SetFixedWidth(260)
	for _, l := range []*qt.QLabel{np.title, np.artist} {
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

	np.timer = qt.NewQTimer2(np.widget.QObject)
	np.timer.OnTimeout(np.tick)

	np.clear()
	np.setRepeat(false, false)
	return np
}

// refreshIcons re-renders and re-applies all bar icons using the current
// application palette (needed when switching between Dark, Light, and System
// color schemes on platforms using drawn fallback icons).
func (np *nowPlaying) refreshIcons() {
	np.playIcon = uiIcon("media-playback-start")
	np.pauseIcon = uiIcon("media-playback-pause")
	np.volumeIcon = uiIcon("audio-volume-high")
	np.mutedIcon = uiIcon("audio-volume-muted")
	np.likedIcon = uiIcon("emblem-favorite")
	np.unlikedIcon = uiIcon("favorite")
	np.repeatIcon = uiIcon("media-playlist-repeat")
	np.repeatOneIcon = uiIcon("media-playlist-repeat-song")

	setThemeIcon(np.prev, "media-skip-backward", "⏮")
	setThemeIcon(np.next, "media-skip-forward", "⏭")
	setThemeIcon(np.shuffle, "media-playlist-shuffle", "Shuffle")
	setThemeIcon(np.eq, "view-media-equalizer", "EQ")
	setThemeIcon(np.devices, "audio-speakers", "Devices")
	np.updatePlayIcon()
	np.updateVolumeIcon(np.volume.Value())
	np.setLikedUI(np.trackLiked)
	np.setRepeat(np.repeatTrack, np.repeatContext)
}

func (np *nowPlaying) cycleRepeat() {
	var next engine.RepeatMode
	switch np.repeatMode() {
	case engine.RepeatOff:
		next = engine.RepeatTrack
	case engine.RepeatTrack:
		next = engine.RepeatContext
	default:
		next = engine.RepeatOff
	}
	np.setRepeat(next == engine.RepeatTrack, next == engine.RepeatContext)
	np.w.setRepeat(next)
}

func (np *nowPlaying) toggleMute() {
	cur := np.volume.Value()
	if cur > 0 {
		np.lastNonZeroVol = cur
		np.volume.SetValue(0)
	} else {
		restore := np.lastNonZeroVol
		if restore <= 0 {
			restore = 50
		}
		np.volume.SetValue(restore)
	}
	np.flushVolume()
}

func (np *nowPlaying) adjustVolume(delta int) {
	v := max(0, min(100, np.volume.Value()+delta))
	np.volume.SetValue(v)
}

func (np *nowPlaying) updateVolumeIcon(v int) {
	if v <= 0 {
		np.muteBtn.SetIcon(np.mutedIcon)
	} else {
		np.muteBtn.SetIcon(np.volumeIcon)
	}
}

func (np *nowPlaying) toggleLike() {
	if np.track.URI == "" || np.w.engine == nil {
		return
	}
	np.likeGen++
	uri := np.track.URI
	want := !np.trackLiked
	np.setLikedUI(want)
	np.w.setTrackLiked(uri, want, func(ok bool) {
		if !ok && np.track.URI == uri {
			np.setLikedUI(!want)
		}
	})
}

func (np *nowPlaying) setLikedUI(liked bool) {
	np.trackLiked = liked
	if liked {
		if np.likedIcon != nil {
			np.like.SetIcon(np.likedIcon)
			np.like.SetText("")
		} else {
			np.like.SetIcon(np.emptyIcon)
			np.like.SetText("♥")
		}
		np.like.SetToolTip("Remove from Liked Songs")
	} else {
		if np.unlikedIcon != nil {
			np.like.SetIcon(np.unlikedIcon)
			np.like.SetText("")
		} else {
			np.like.SetIcon(np.emptyIcon)
			np.like.SetText("♡")
		}
		np.like.SetToolTip("Save to Liked Songs")
	}
}

func (np *nowPlaying) refreshLikedState(uri string) {
	np.likeGen++
	gen := np.likeGen
	e := np.w.engine
	if e == nil || uri == "" {
		np.like.SetEnabled(false)
		np.setLikedUI(false)
		return
	}
	np.like.SetEnabled(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		states, err := e.GetLiked(ctx, []string{uri})
		if err != nil {
			np.w.log.Warn("reading liked state", "uri", uri, "error", err)
			return
		}
		liked := states[uri]
		mainthread.Start(func() {
			if np.likeGen == gen && np.track.URI == uri && !np.w.quitting {
				np.setLikedUI(liked)
			}
		})
	}()
}

func (np *nowPlaying) stopTimers() {
	np.timer.Stop()
	np.volTimer.Stop()
}

func (np *nowPlaying) seekTo(pos int64) {
	if np.track.URI == "" {
		return
	}
	if np.track.DurationMs > 0 {
		pos = max(0, min(pos, int64(np.track.DurationMs)))
	} else {
		pos = max(0, pos)
	}
	np.setPosition(pos)
	if np.w.lyrics != nil {
		np.w.lyrics.follow()
	}
	np.w.command(func(e *engine.Engine, ctx context.Context) error { return e.Seek(ctx, pos) })
}

func (np *nowPlaying) flushVolume() {
	np.volTimer.Stop()
	if !np.volumeDirty {
		return
	}
	np.volumeDirty = false
	v := np.pendingVolume
	np.w.command(func(e *engine.Engine, ctx context.Context) error { return e.SetVolume(ctx, v) })
}

func (np *nowPlaying) clear() {
	np.track = model.Track{}
	np.playing = false
	np.lastNotifiedURI = ""
	np.timer.Stop()
	np.like.SetEnabled(false)
	np.setLikedUI(false)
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
		// Re-anchor to the engine's true playback position right when audio
		// starts/resumes so synced lyrics don't drift behind the audio stream.
		np.setPosition(data.Position)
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
	if status.Track == nil || status.Stopped {
		np.clear()
		return
	}
	np.setTrack(engine.TrackFromApi(status.Track))
	np.setPosition(status.Track.Position)
	np.setPlaying(!status.Paused)
}

func (np *nowPlaying) setTrack(track model.Track) {
	uriChanged := track.URI != np.track.URI
	coverChanged := track.CoverURL != np.track.CoverURL
	np.track = track

	if coverChanged {
		np.cover.Clear()
		if track.CoverURL != "" {
			np.loadCover(track.CoverURL, uriChanged)
		}
	}

	setElidedText(np.title, track.Name)
	setElidedText(np.artist, track.ArtistNames())
	np.position.SetRange(0, max(track.DurationMs, 0))
	np.duration.SetText(formatDuration(track.DurationMs))

	if track.URI != "" && (uriChanged || (np.w.engine != nil && !np.like.IsEnabled())) {
		np.refreshLikedState(track.URI)
	}
	if uriChanged && track.URI != "" && track.CoverURL == "" {
		np.maybeNotifyTrack(track, nil)
	}
}

func (np *nowPlaying) maybeNotifyTrack(track model.Track, cover []byte) {
	if !np.w.trackNotifications || track.URI == "" || track.URI == np.lastNotifiedURI {
		return
	}
	if np.w.window.IsVisible() && np.w.window.IsActiveWindow() {
		return
	}
	np.lastNotifiedURI = track.URI
	body := track.ArtistNames()
	if track.Album != "" {
		if body != "" {
			body += " — " + track.Album
		} else {
			body = track.Album
		}
	}
	kf6.Notify("notification", track.Name, body, "tenebraefy", cover)
}

func (np *nowPlaying) loadCover(url string, notifyOnLoad bool) {
	trackSnapshot := np.track
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		data, err := np.w.covers.get(ctx, url)
		if err != nil {
			np.w.log.Warn("loading cover", "url", url, "error", err)
			return
		}

		mainthread.Start(func() {
			if np.track.CoverURL != url || np.w.quitting {
				return
			}
			pixmap := qt.NewQPixmap()
			defer pixmap.Delete()
			if !pixmap.LoadFromDataWithData(data) {
				return
			}
			dpr := np.cover.DevicePixelRatioF()
			if dpr <= 0 {
				dpr = 1
			}
			px := max(int(float64(coverSize)*dpr+0.5), 1)
			thumb := pixmap.Scaled3(px, px, qt.KeepAspectRatio, qt.SmoothTransformation)
			thumb.SetDevicePixelRatio(dpr)
			np.cover.SetPixmap(thumb)

			if notifyOnLoad {
				np.maybeNotifyTrack(trackSnapshot, data)
			}
		})
	}()
}

func (np *nowPlaying) setPlaying(playing bool) {
	np.setPosition(np.currentPosition())
	np.playing = playing
	if playing {
		if !np.timer.IsActive() {
			np.timer.Start(500)
		}
	} else {
		np.timer.Stop()
	}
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
	return max(pos, 0)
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
	icon, text, tip := np.repeatIcon, "Repeat", "Repeat: off (Ctrl+R). Click to repeat the song."
	switch mode {
	case engine.RepeatTrack:
		icon, text, tip = np.repeatOneIcon, "Repeat 1", "Repeat: this song (Ctrl+R). Click to repeat the playlist."
	case engine.RepeatContext:
		tip = "Repeat: this playlist (Ctrl+R). Click to turn repeat off."
	}
	if icon != nil {
		np.repeat.SetIcon(icon)
		np.repeat.SetText("")
	} else {
		np.repeat.SetIcon(np.emptyIcon)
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

// setThemeIcon gives b the icon theme's icon called name (falling back to a
// crisp vector icon on platforms without a Freedesktop icon theme, or text).
func setThemeIcon(b *qt.QToolButton, name, fallback string) {
	if icon := uiIcon(name); icon != nil && !icon.IsNull() {
		b.SetIcon(icon)
	} else {
		b.SetText(fallback)
	}
}

// trackHeading formats a track's title and artists for headings and tooltips.
func trackHeading(track model.Track) string {
	artists := track.ArtistNames()
	if artists == "" {
		return track.Name
	}
	return track.Name + " · " + artists
}

func formatDuration(ms int) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
