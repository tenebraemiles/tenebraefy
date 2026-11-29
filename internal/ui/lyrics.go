package ui

import (
	"context"
	"errors"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// lyricsSyncInterval is how often the highlighted line follows playback.
const lyricsSyncInterval = 200 * time.Millisecond

// lyricsView shows the lyrics of the playing track in place of the track
// list, highlighting the line being sung when the lyrics are synced.
type lyricsView struct {
	w *Window

	widget  *qt.QWidget
	title   *qt.QLabel
	pages   *qt.QStackedWidget
	lines   *qt.QListWidget
	credit  *qt.QLabel
	message *qt.QLabel
	timer   *qt.QTimer

	// uri is the track the view is about, lyrics its lyrics once loaded.
	uri    string
	lyrics *model.Lyrics
	// current is the highlighted line, -1 for none.
	current int
	// cache holds fetched lyrics by track URI; nil marks a track without.
	cache map[string]*model.Lyrics

	normalFont, currentFont *qt.QFont
	dim, bright             *qt.QBrush
}

func newLyricsView(w *Window) *lyricsView {
	l := &lyricsView{w: w, current: -1, cache: map[string]*model.Lyrics{}}

	l.title = qt.NewQLabel2()
	l.title.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	l.title.SetWordWrap(true)

	l.lines = qt.NewQListWidget2()
	l.lines.SetSelectionMode(qt.QAbstractItemView__NoSelection)
	l.lines.SetFocusPolicy(qt.NoFocus)
	l.lines.SetFrameShape(qt.QFrame__NoFrame)
	l.lines.SetWordWrap(true)
	// The view scrolls itself as the song plays; the wheel still scrolls it.
	l.lines.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	l.lines.SetVerticalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	l.lines.SetStyleSheet("QListWidget { background: transparent; } QListWidget::item { padding: 6px; }")

	l.normalFont = l.lines.Font()
	l.normalFont.SetPointSize(l.normalFont.PointSize() + 4)
	l.currentFont = qt.NewQFont5(l.normalFont)
	l.currentFont.SetBold(true)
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
	layout.AddWidget(l.title.QWidget)
	layout.AddWidget2(l.pages.QWidget, 1)
	l.widget.SetLayout(layout.QLayout)

	l.timer = qt.NewQTimer2(l.widget.QObject)
	l.timer.OnTimeout(l.follow)

	return l
}

// start shows the lyrics of track and keeps them in step with playback.
func (l *lyricsView) start(track model.Track) {
	l.show(track)
	l.timer.Start(int(lyricsSyncInterval.Milliseconds()))
}

// stop stops following playback. The view forgets its track, so showing it
// again loads the lyrics anew if they failed to load; fetched ones stay
// cached.
func (l *lyricsView) stop() {
	l.timer.Stop()
	l.uri = ""
}

// show switches the view to track, loading its lyrics unless they are cached.
func (l *lyricsView) show(track model.Track) {
	if track.URI == l.uri && track.URI != "" {
		return
	}
	l.uri, l.lyrics, l.current = track.URI, nil, -1

	if track.URI == "" {
		l.title.SetText("Lyrics")
		l.showMessage("Play a song to see its lyrics.")
		return
	}
	l.title.SetText(track.Name + " · " + track.ArtistNames())

	if lyrics, ok := l.cache[track.URI]; ok {
		l.render(lyrics)
		return
	}

	e := l.w.engine
	if e == nil {
		l.showMessage("Log in to see lyrics.")
		return
	}
	l.showMessage("Loading lyrics…")

	uri := track.URI
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		lyrics, err := e.Lyrics(ctx, uri)

		mainthread.Start(func() {
			switch {
			case err == nil, errors.Is(err, engine.ErrNoLyrics):
				l.cache[uri] = lyrics
			case l.uri == uri && errors.Is(err, daemon.ErrNoSession):
				l.showMessage("Log in to see lyrics.")
			case l.uri == uri:
				l.w.log.Warn("loading lyrics", "uri", uri, "error", err)
				l.showMessage("Couldn't load the lyrics of this song.")
			}
			if l.uri == uri && (err == nil || errors.Is(err, engine.ErrNoLyrics)) {
				l.render(lyrics)
			}
		})
	}()
}

func (l *lyricsView) showMessage(text string) {
	l.message.SetText(text)
	l.pages.SetCurrentWidget(l.message.QWidget)
}

// render lists the lyrics, or explains that there are none.
func (l *lyricsView) render(lyrics *model.Lyrics) {
	if lyrics == nil {
		l.showMessage("No lyrics available for this song.")
		return
	}
	l.lyrics, l.current = lyrics, -1

	l.lines.Clear()
	for _, line := range lyrics.Lines {
		text := line.Text
		if text == "" {
			text = "♪"
		}
		item := qt.NewQListWidgetItem2(text)
		item.SetTextAlignment2(qt.AlignCenter)
		item.SetFont(l.normalFont)
		// Synced lyrics are dimmed except for the line being sung.
		if lyrics.Synced {
			item.SetForeground(l.dim)
		}
		l.lines.AddItemWithItem(item)
	}

	credit := ""
	if lyrics.Provider != "" {
		credit = "Lyrics provided by " + lyrics.Provider
	}
	if !lyrics.Synced {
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

// follow highlights the line being sung and keeps it centred.
func (l *lyricsView) follow() {
	if l.lyrics == nil || !l.lyrics.Synced || l.w.np.track.URI != l.uri {
		return
	}

	pos := l.w.np.currentPosition()
	line := -1
	for i, ln := range l.lyrics.Lines {
		if ln.StartMs > pos {
			break
		}
		line = i
	}
	if line == l.current {
		return
	}

	if old := l.lines.Item(l.current); l.current >= 0 && old != nil {
		old.SetFont(l.normalFont)
		old.SetForeground(l.dim)
	}
	l.current = line
	if line < 0 {
		l.lines.ScrollToTop()
		return
	}

	item := l.lines.Item(line)
	item.SetFont(l.currentFont)
	item.SetForeground(l.bright)
	l.lines.ScrollToItem2(item, qt.QAbstractItemView__PositionAtCenter)
}
