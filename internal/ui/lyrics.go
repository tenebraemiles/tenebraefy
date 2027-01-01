package ui

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/lyrics"
	"github.com/tenebraemiles/tenebraefy/internal/model"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
)

const (
	// lyricsCacheSize bounds how many tracks' lyrics stay cached in memory.
	lyricsCacheSize = 128
	// defaultLyricsLeadMs compensates for UI paint and audio pipeline lead so
	// lines highlight right as vocals begin rather than slightly behind them.
	defaultLyricsLeadMs = 150
	// lyricsMinScheduleMs and lyricsMaxScheduleMs bound the single-shot timer
	// delay between phrase transitions.
	lyricsMinScheduleMs = 16
	lyricsMaxScheduleMs = 1000
)

// lyricsView shows the lyrics of the playing track in place of the track
// list, highlighting the line being sung when the lyrics are synced and
// letting the user click any line to seek or adjust sync offset live.
type lyricsView struct {
	w      *Window
	lrclib *lyrics.Client

	widget      *qt.QWidget
	title       *qt.QLabel
	offsetLabel *qt.QLabel
	offsetBar   *qt.QWidget
	fontBtn     *qt.QToolButton
	pages       *qt.QStackedWidget
	lines       *qt.QListWidget
	credit      *qt.QLabel
	message     *qt.QLabel
	timer       *qt.QTimer

	// active is true while the lyrics view is selected in the middle panel.
	active bool
	// uri is the track the view is about, lyrics its lyrics once loaded.
	uri    string
	lyrics *model.Lyrics
	// current is the highlighted line, -1 for none.
	current int
	// offsetMs is the user-configured fine-tune sync offset in milliseconds.
	offsetMs int
	// fontSpec is the serialized custom QFont string (empty = default font).
	fontSpec string
	// cache holds fetched lyrics by track URI; nil marks a track without.
	// Accessed exclusively on the Qt main thread.
	cache *lyricsCache
	// spotifyForbidden skips Spotify's color-lyrics endpoint once it has
	// refused the session with 403, avoiding futile requests on every track.
	spotifyForbidden bool

	normalFont, currentFont *qt.QFont
	dim, bright             *qt.QBrush
}

type lyricsCacheEntry struct {
	uri    string
	lyrics *model.Lyrics
}

type lyricsCache struct {
	max   int
	byURI map[string]*list.Element
	order *list.List
}

func newLyricsCache(maxEntries int) *lyricsCache {
	return &lyricsCache{
		max:   maxEntries,
		byURI: make(map[string]*list.Element, maxEntries),
		order: list.New(),
	}
}

func (c *lyricsCache) Get(uri string) (*model.Lyrics, bool) {
	if elem, ok := c.byURI[uri]; ok {
		c.order.MoveToFront(elem)
		return elem.Value.(*lyricsCacheEntry).lyrics, true
	}
	return nil, false
}

func (c *lyricsCache) Add(uri string, ly *model.Lyrics) {
	if elem, ok := c.byURI[uri]; ok {
		elem.Value.(*lyricsCacheEntry).lyrics = ly
		c.order.MoveToFront(elem)
		return
	}
	elem := c.order.PushFront(&lyricsCacheEntry{uri: uri, lyrics: ly})
	c.byURI[uri] = elem
	for c.order.Len() > c.max {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		entry := oldest.Value.(*lyricsCacheEntry)
		c.order.Remove(oldest)
		delete(c.byURI, entry.uri)
	}
}

func newLyricsView(w *Window) *lyricsView {
	l := &lyricsView{
		w:       w,
		lrclib:  lyrics.New(),
		current: -1,
		cache:   newLyricsCache(lyricsCacheSize),
	}

	l.title = qt.NewQLabel2()
	l.title.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	l.title.SetWordWrap(true)

	// Live sync offset controls (-100ms / label / +100ms / reset).
	earlier := qt.NewQToolButton2()
	earlier.SetText("−")
	earlier.SetAutoRaise(true)
	earlier.SetToolTip("Delay lyrics by 100 ms")
	earlier.OnClicked(func() { l.nudgeOffset(-100) })

	l.offsetLabel = qt.NewQLabel3("Sync: 0 ms")
	l.offsetLabel.SetStyleSheet("color: palette(placeholder-text); font-size: 9pt;")
	l.offsetLabel.SetToolTip("Lyrics sync adjustment (positive shows lines earlier)")

	later := qt.NewQToolButton2()
	later.SetText("+")
	later.SetAutoRaise(true)
	later.SetToolTip("Advance lyrics by 100 ms")
	later.OnClicked(func() { l.nudgeOffset(100) })

	reset := qt.NewQToolButton2()
	reset.SetText("Reset")
	reset.SetAutoRaise(true)
	reset.SetToolTip("Reset lyrics sync offset to 0 ms")
	reset.OnClicked(func() { l.setOffset(0, true) })

	l.offsetBar = qt.NewQWidget2()
	offsetLayout := qt.NewQHBoxLayout2()
	offsetLayout.SetContentsMargins(0, 0, 0, 0)
	offsetLayout.SetSpacing(2)
	offsetLayout.AddWidget(earlier.QWidget)
	offsetLayout.AddWidget(l.offsetLabel.QWidget)
	offsetLayout.AddWidget(later.QWidget)
	offsetLayout.AddWidget(reset.QWidget)
	l.offsetBar.SetLayout(offsetLayout.QLayout)
	l.offsetBar.SetVisible(false)

	l.fontBtn = qt.NewQToolButton2()
	setThemeIcon(l.fontBtn, "preferences-desktop-font", "Font")
	l.fontBtn.SetAutoRaise(true)
	l.fontBtn.SetToolTip("Customize lyrics font…")
	l.fontBtn.OnClicked(l.chooseFont)

	headerRow := qt.NewQHBoxLayout2()
	headerRow.SetContentsMargins(0, 0, 0, 0)
	headerRow.AddWidget2(l.title.QWidget, 1)
	headerRow.AddWidget(l.offsetBar)
	headerRow.AddWidget(l.fontBtn.QWidget)

	l.lines = qt.NewQListWidget2()
	l.lines.SetSelectionMode(qt.QAbstractItemView__NoSelection)
	l.lines.SetFocusPolicy(qt.NoFocus)
	l.lines.SetFrameShape(qt.QFrame__NoFrame)
	l.lines.SetWordWrap(true)
	l.lines.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	l.lines.SetVerticalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	l.lines.SetStyleSheet(
		"QListWidget { background: transparent; } " +
			"QListWidget::item { padding: 6px; border-radius: 4px; } " +
			"QListWidget::item:hover { background: palette(alternate-base); }")
	// Click any synced line to seek straight to that phrase.
	l.lines.OnItemClicked(func(item *qt.QListWidgetItem) {
		if l.lyrics == nil || !l.lyrics.Synced || l.w.np.track.URI != l.uri {
			return
		}
		row := l.lines.Row(item)
		if row < 0 || row >= len(l.lyrics.Lines) {
			return
		}
		l.w.np.seekTo(l.lyrics.Lines[row].StartMs)
	})

	l.setFont("", false)
	palette := l.lines.Palette()
	l.bright = qt.NewQBrush3(palette.ColorWithCr(qt.QPalette__Text))
	l.dim = qt.NewQBrush3(palette.ColorWithCr(qt.QPalette__PlaceholderText))

	l.credit = qt.NewQLabel2()
	l.credit.SetAlignment(qt.AlignCenter)
	l.credit.SetWordWrap(true)
	l.credit.SetStyleSheet("color: palette(placeholder-text);")

	linesPage := qt.NewQWidget2()
	linesLayout := qt.NewQVBoxLayout2()
	linesLayout.SetContentsMargins(0, 0, 0, 0)
	linesLayout.AddWidget2(l.lines.QWidget, 1)
	linesLayout.AddWidget(l.credit.QWidget)
	linesPage.SetLayout(linesLayout.QLayout)

	l.message = qt.NewQLabel2()
	l.message.SetAlignment(qt.AlignCenter)
	l.message.SetWordWrap(true)
	l.message.SetStyleSheet("font-size: 12pt; color: palette(placeholder-text); padding: 24px;")

	l.pages = qt.NewQStackedWidget2()
	l.pages.AddWidget(linesPage)
	l.pages.AddWidget(l.message.QWidget)

	l.widget = qt.NewQWidget2()
	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddLayout(headerRow.QLayout)
	layout.AddWidget2(l.pages.QWidget, 1)
	l.widget.SetLayout(layout.QLayout)

	l.timer = qt.NewQTimer2(l.widget.QObject)
	l.timer.SetSingleShot(true)
	l.timer.OnTimeout(l.follow)

	if prefs, err := settings.Load(w.configDir); err == nil {
		l.setOffset(prefs.LyricsOffsetMs, false)
		if prefs.LyricsFont != "" {
			l.setFont(prefs.LyricsFont, false)
		}
	}

	return l
}

func (l *lyricsView) refreshTheme() {
	setThemeIcon(l.fontBtn, "preferences-desktop-font", "Font")
	palette := l.lines.Palette()
	if l.bright != nil {
		l.bright.Delete()
	}
	if l.dim != nil {
		l.dim.Delete()
	}
	l.bright = qt.NewQBrush3(palette.ColorWithCr(qt.QPalette__Text))
	l.dim = qt.NewQBrush3(palette.ColorWithCr(qt.QPalette__PlaceholderText))

	if l.lyrics != nil && l.lyrics.Synced {
		for row := 0; row < l.lines.Count(); row++ {
			item := l.lines.Item(row)
			if item == nil {
				continue
			}
			if row == l.current {
				item.SetForeground(l.bright)
			} else {
				item.SetForeground(l.dim)
			}
		}
	}
}

func (l *lyricsView) defaultLyricsFont() *qt.QFont {
	base := l.lines.Font()
	f := qt.NewQFont5(base)
	if pt := f.PointSize(); pt > 0 {
		f.SetPointSize(pt + 4)
	} else {
		f.SetPointSize(14)
	}
	return f
}

func (l *lyricsView) buildLyricsFont(spec string) *qt.QFont {
	if spec != "" {
		f := qt.NewQFont()
		if f.FromString(spec) {
			return f
		}
		f.Delete()
	}
	return l.defaultLyricsFont()
}

func (l *lyricsView) chooseFont() {
	var ok bool
	chosen := qt.QFontDialog_GetFont5(&ok, l.normalFont, l.w.window.QWidget, "Choose Lyrics Font")
	if !ok {
		return
	}
	l.setFont(chosen.ToString(), true)
}

func (l *lyricsView) setFont(spec string, persist bool) {
	nextNormal := l.buildLyricsFont(spec)
	nextCurrent := qt.NewQFont5(nextNormal)
	if nextNormal.Bold() {
		if pt := nextNormal.PointSizeF(); pt > 0 {
			nextCurrent.SetPointSizeF(pt + 2)
		}
	} else {
		nextCurrent.SetBold(true)
	}

	if l.normalFont != nil {
		l.normalFont.Delete()
	}
	if l.currentFont != nil {
		l.currentFont.Delete()
	}
	l.normalFont = nextNormal
	l.currentFont = nextCurrent
	l.fontSpec = spec

	// Re-apply font live to any currently rendered lyrics lines.
	if count := l.lines.Count(); count > 0 {
		l.lines.SetUpdatesEnabled(false)
		for row := 0; row < count; row++ {
			item := l.lines.Item(row)
			if item == nil {
				continue
			}
			if l.lyrics != nil && l.lyrics.Synced && row == l.current {
				item.SetFont(l.currentFont)
			} else {
				item.SetFont(l.normalFont)
			}
		}
		l.lines.SetUpdatesEnabled(true)
		l.lines.DoItemsLayout()
		if l.current >= 0 {
			if item := l.lines.Item(l.current); item != nil {
				l.lines.ScrollToItem2(item, qt.QAbstractItemView__PositionAtCenter)
			}
		}
	}

	if persist {
		prefs, err := settings.Load(l.w.configDir)
		if err == nil {
			prefs.LyricsFont = spec
			if err := settings.Save(l.w.configDir, prefs); err != nil {
				l.w.log.Warn("saving lyrics font", "error", err)
			}
		}
	}
}

func describeLyricsFont(spec string, fallback *qt.QFont) string {
	var f *qt.QFont
	isDefault := true
	if spec != "" {
		parsed := qt.NewQFont()
		defer parsed.Delete()
		if parsed.FromString(spec) {
			f = parsed
			isDefault = false
		}
	}
	if f == nil {
		f = fallback
	}
	if f == nil {
		return "Default"
	}
	desc := f.Family()
	if pt := f.PointSize(); pt > 0 {
		desc = fmt.Sprintf("%s, %d pt", desc, pt)
	} else if px := f.PixelSize(); px > 0 {
		desc = fmt.Sprintf("%s, %d px", desc, px)
	}
	if style := f.StyleName(); style != "" && style != "Regular" && style != "Normal" {
		desc += " (" + style + ")"
	}
	if isDefault {
		return "Default (" + desc + ")"
	}
	return desc
}

func (l *lyricsView) nudgeOffset(deltaMs int) {
	l.setOffset(l.offsetMs+deltaMs, true)
}

func (l *lyricsView) setOffset(ms int, persist bool) {
	ms = max(settings.MinLyricsOffsetMs, min(ms, settings.MaxLyricsOffsetMs))
	l.offsetMs = ms
	if ms > 0 {
		l.offsetLabel.SetText(fmt.Sprintf("Sync: +%d ms", ms))
	} else {
		l.offsetLabel.SetText(fmt.Sprintf("Sync: %d ms", ms))
	}
	if persist {
		prefs, err := settings.Load(l.w.configDir)
		if err == nil {
			prefs.LyricsOffsetMs = ms
			if err := settings.Save(l.w.configDir, prefs); err != nil {
				l.w.log.Warn("saving lyrics offset", "error", err)
			}
		}
	}
	l.follow()
}

// resetSession forgets per-session state such as whether Spotify's lyrics
// endpoint refused the previous session.
func (l *lyricsView) resetSession() {
	l.spotifyForbidden = false
}

// start shows the lyrics of track and keeps them in step with playback.
func (l *lyricsView) start(track model.Track) {
	l.active = true
	l.show(track)
	l.follow()
}

// stop pauses playback tracking. If lyrics had failed to load, the track is
// forgotten so reopening retries; loaded lyrics stay on screen so switching
// views back and forth does not rebuild the widget.
func (l *lyricsView) stop() {
	l.active = false
	l.timer.Stop()
	if l.lyrics == nil {
		l.uri = ""
	}
}

// syncTimer updates the highlight and arms (or stops) the exact-deadline timer.
func (l *lyricsView) syncTimer() {
	if !l.active || l.lyrics == nil || !l.lyrics.Synced || !l.w.np.playing {
		l.timer.Stop()
		return
	}
	l.follow()
}

// show switches the view to track, loading its lyrics unless they are cached.
func (l *lyricsView) show(track model.Track) {
	if track.URI == l.uri && track.URI != "" {
		l.follow()
		return
	}
	l.uri, l.lyrics, l.current = track.URI, nil, -1
	l.timer.Stop()
	l.offsetBar.SetVisible(false)

	if track.URI == "" {
		l.title.SetText("Lyrics")
		l.showMessage("Play a song to see its lyrics.")
		return
	}
	l.title.SetText(trackHeading(track))

	if cached, ok := l.cache.Get(track.URI); ok {
		l.render(cached)
		return
	}

	e := l.w.engine
	if e == nil {
		l.showMessage("Log in to see lyrics.")
		return
	}
	l.showMessage("Loading lyrics…")

	uri := track.URI
	skipSpotify := l.spotifyForbidden
	lrclib := l.lrclib
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()

		var (
			got       *model.Lyrics
			err       error
			forbidden bool
		)
		if !skipSpotify {
			got, err = e.Lyrics(ctx, uri)
			if errors.Is(err, engine.ErrLyricsForbidden) {
				forbidden = true
				l.w.log.Info("Spotify refused lyrics (403); using LRCLIB fallback", "error", err)
			}
		}

		// Fall back to LRCLIB whenever Spotify refused the session (403) or
		// had no lyrics for this track.
		if skipSpotify || forbidden || errors.Is(err, engine.ErrNoLyrics) {
			lrc, lrcErr := lrclib.Fetch(ctx, track)
			switch {
			case lrcErr == nil:
				got, err = lrc, nil
			case errors.Is(lrcErr, lyrics.ErrNotFound):
				got, err = nil, engine.ErrNoLyrics
			default:
				got, err = nil, lrcErr
			}
		}

		mainthread.Start(func() {
			if l.w.quitting {
				return
			}
			if forbidden && l.w.engine == e {
				l.spotifyForbidden = true
			}
			switch {
			case err == nil, errors.Is(err, engine.ErrNoLyrics):
				l.cache.Add(uri, got)
			case errors.Is(err, daemon.ErrNoSession):
				if l.uri == uri {
					l.showMessage("Log in to see lyrics.")
				}
			default:
				l.w.log.Warn("loading lyrics", "uri", uri, "error", err)
				if l.uri == uri {
					l.showMessage("Couldn't load the lyrics of this song.")
				}
			}
			if l.uri == uri && (err == nil || errors.Is(err, engine.ErrNoLyrics)) {
				l.render(got)
			}
		})
	}()
}

func (l *lyricsView) showMessage(text string) {
	l.offsetBar.SetVisible(false)
	l.message.SetText(text)
	l.pages.SetCurrentWidget(l.message.QWidget)
}

// render lists the lyrics, or explains that there are none.
func (l *lyricsView) render(ly *model.Lyrics) {
	if ly == nil {
		l.lyrics = nil
		l.timer.Stop()
		l.showMessage("No lyrics available for this song.")
		return
	}
	l.lyrics, l.current = ly, -1
	l.offsetBar.SetVisible(ly.Synced)

	l.lines.SetUpdatesEnabled(false)
	l.lines.Clear()
	for _, line := range ly.Lines {
		text := line.Text
		if text == "" {
			text = "♪"
		}
		item := qt.NewQListWidgetItem2(text)
		item.SetTextAlignment2(qt.AlignCenter)
		item.SetFont(l.normalFont)
		// Synced lyrics are dimmed except for the line being sung.
		if ly.Synced {
			item.SetForeground(l.dim)
		}
		l.lines.AddItemWithItem(item)
	}
	l.lines.SetUpdatesEnabled(true)

	credit := ""
	if ly.Provider != "" {
		credit = "Lyrics provided by " + ly.Provider
	}
	if ly.Synced {
		if credit != "" {
			credit += " · "
		}
		credit += "Click any line to jump there"
	} else {
		if credit != "" {
			credit += ". "
		}
		credit += "These lyrics aren't synced to the song."
	}
	l.credit.SetText(credit)
	l.credit.SetVisible(credit != "")

	l.pages.SetCurrentIndex(0)
	l.lines.ScrollToTop()
	l.follow()
}

// follow highlights the line being sung, keeps it centred, and schedules a
// single-shot timer for the exact start of the next line.
func (l *lyricsView) follow() {
	if l.lyrics == nil || !l.lyrics.Synced || l.w.np.track.URI != l.uri {
		l.timer.Stop()
		return
	}

	pos := l.w.np.currentPosition() + defaultLyricsLeadMs + int64(l.offsetMs)
	lines := l.lyrics.Lines
	line := sort.Search(len(lines), func(i int) bool {
		return lines[i].StartMs > pos
	}) - 1

	if line != l.current {
		if old := l.lines.Item(l.current); l.current >= 0 && old != nil {
			old.SetFont(l.normalFont)
			old.SetForeground(l.dim)
		}
		l.current = line
		if line < 0 {
			l.lines.ScrollToTop()
		} else if item := l.lines.Item(line); item != nil {
			item.SetFont(l.currentFont)
			item.SetForeground(l.bright)
			l.lines.ScrollToItem2(item, qt.QAbstractItemView__PositionAtCenter)
		}
	}

	// Arm a single-shot timer for the exact boundary of the next lyric line.
	if !l.active || !l.w.np.playing {
		l.timer.Stop()
		return
	}
	nextIdx := line + 1
	if nextIdx >= len(lines) {
		l.timer.Stop()
		return
	}
	waitMs := lines[nextIdx].StartMs - pos
	waitMs = max(lyricsMinScheduleMs, min(waitMs, lyricsMaxScheduleMs))
	l.timer.Start(int(waitMs))
}
