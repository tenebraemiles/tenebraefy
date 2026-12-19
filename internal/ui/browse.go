package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// configureTrackTable applies standard Spotify-like table styling to a track
// table widget.
func configureTrackTable(t *qt.QTableWidget) {
	t.SetColumnCount(5)
	t.SetHorizontalHeaderLabels([]string{"#", "Title", "Artist", "Album", "Duration"})
	t.SetEditTriggers(qt.QAbstractItemView__NoEditTriggers)
	t.SetSelectionBehavior(qt.QAbstractItemView__SelectRows)
	t.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	t.SetAlternatingRowColors(true)
	t.SetShowGrid(false)
	t.VerticalHeader().SetVisible(false)
	t.SetContextMenuPolicy(qt.CustomContextMenu)
	header := t.HorizontalHeader()
	header.SetSectionResizeMode(qt.QHeaderView__Interactive)
	header.SetSectionResizeMode2(colTitle, qt.QHeaderView__Stretch)
	header.SetSectionResizeMode2(colNumber, qt.QHeaderView__ResizeToContents)
	header.SetSectionResizeMode2(colDuration, qt.QHeaderView__ResizeToContents)
	header.ResizeSection(colArtist, 200)
	header.ResizeSection(colAlbum, 200)
}

func fillTrackTable(t *qt.QTableWidget, tracks []model.Track) {
	t.SetUpdatesEnabled(false)
	defer t.SetUpdatesEnabled(true)

	t.SetRowCount(len(tracks))
	for row, tr := range tracks {
		name := tr.Name
		if name == "" {
			name = "…"
		}
		dur := ""
		if tr.DurationMs > 0 {
			dur = formatDuration(tr.DurationMs)
		}
		cells := [5]string{
			colNumber:   strconv.Itoa(row + 1),
			colTitle:    name,
			colArtist:   tr.ArtistNames(),
			colAlbum:    tr.Album,
			colDuration: dur,
		}
		for col, text := range cells {
			if item := t.Item(row, col); item != nil {
				item.SetText(text)
				continue
			}
			item := qt.NewQTableWidgetItem2(text)
			if col == colNumber || col == colDuration {
				item.SetTextAlignment2(qt.AlignRight | qt.AlignVCenter)
			}
			t.SetItem(row, col, item)
		}
	}
}

func configureAlbumTable(t *qt.QTableWidget) {
	t.SetColumnCount(4)
	t.SetHorizontalHeaderLabels([]string{"Album", "Artist", "Released", "Tracks"})
	t.SetEditTriggers(qt.QAbstractItemView__NoEditTriggers)
	t.SetSelectionBehavior(qt.QAbstractItemView__SelectRows)
	t.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	t.SetAlternatingRowColors(true)
	t.SetShowGrid(false)
	t.VerticalHeader().SetVisible(false)
	header := t.HorizontalHeader()
	header.SetSectionResizeMode(qt.QHeaderView__Interactive)
	header.SetSectionResizeMode2(0, qt.QHeaderView__Stretch)
	header.ResizeSection(1, 220)
	header.SetSectionResizeMode2(2, qt.QHeaderView__ResizeToContents)
	header.SetSectionResizeMode2(3, qt.QHeaderView__ResizeToContents)
}

func fillAlbumTable(t *qt.QTableWidget, albums []model.Album) {
	t.SetUpdatesEnabled(false)
	defer t.SetUpdatesEnabled(true)

	t.SetRowCount(len(albums))
	for row, a := range albums {
		year := a.ReleaseDate
		if len(year) > 4 {
			year = year[:4]
		}
		tracksStr := ""
		if a.TotalTracks > 0 {
			tracksStr = strconv.Itoa(a.TotalTracks)
		}
		cells := [4]string{a.Name, a.ArtistNames(), year, tracksStr}
		for col, text := range cells {
			if item := t.Item(row, col); item != nil {
				item.SetText(text)
				continue
			}
			item := qt.NewQTableWidgetItem2(text)
			if col >= 2 {
				item.SetTextAlignment2(qt.AlignRight | qt.AlignVCenter)
			}
			t.SetItem(row, col, item)
		}
	}
}

func configureArtistTable(t *qt.QTableWidget) {
	t.SetColumnCount(3)
	t.SetHorizontalHeaderLabels([]string{"Artist", "Genres", "Followers"})
	t.SetEditTriggers(qt.QAbstractItemView__NoEditTriggers)
	t.SetSelectionBehavior(qt.QAbstractItemView__SelectRows)
	t.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	t.SetAlternatingRowColors(true)
	t.SetShowGrid(false)
	t.VerticalHeader().SetVisible(false)
	header := t.HorizontalHeader()
	header.SetSectionResizeMode(qt.QHeaderView__Interactive)
	header.SetSectionResizeMode2(0, qt.QHeaderView__Stretch)
	header.ResizeSection(1, 260)
	header.SetSectionResizeMode2(2, qt.QHeaderView__ResizeToContents)
}

func fillArtistTable(t *qt.QTableWidget, artists []model.Artist) {
	t.SetUpdatesEnabled(false)
	defer t.SetUpdatesEnabled(true)

	t.SetRowCount(len(artists))
	for row, a := range artists {
		genres := strings.Join(a.Genres, ", ")
		followers := ""
		if a.Followers > 0 {
			followers = formatCount(a.Followers)
		}
		cells := [3]string{a.Name, genres, followers}
		for col, text := range cells {
			if item := t.Item(row, col); item != nil {
				item.SetText(text)
				continue
			}
			item := qt.NewQTableWidgetItem2(text)
			if col == 2 {
				item.SetTextAlignment2(qt.AlignRight | qt.AlignVCenter)
			}
			t.SetItem(row, col, item)
		}
	}
}

func formatCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return strconv.Itoa(n)
	}
}

// --- Home View ---

type homeView struct {
	w      *Window
	widget *qt.QWidget
	tabs   *qt.QTabWidget
	status *qt.QLabel

	recentTable  *qt.QTableWidget
	topTracksTab *qt.QTableWidget
	topArtistTab *qt.QTableWidget

	recentTracks []model.Track
	topTracks    []model.Track
	topArtists   []model.Artist
}

func newHomeView(w *Window) *homeView {
	h := &homeView{w: w, widget: qt.NewQWidget2()}

	heading := qt.NewQLabel3("Home")
	heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	h.status = qt.NewQLabel2()
	h.status.SetStyleSheet("color: palette(placeholder-text);")

	refreshBtn := qt.NewQToolButton2()
	setThemeIcon(refreshBtn, "view-refresh", "Refresh")
	refreshBtn.SetToolTip("Refresh Home")
	refreshBtn.SetAutoRaise(true)
	refreshBtn.OnClicked(func() { w.loadHome() })

	headerRow := qt.NewQHBoxLayout2()
	headerRow.SetContentsMargins(0, 0, 0, 0)
	headerRow.AddWidget(heading.QWidget)
	headerRow.AddSpacing(8)
	headerRow.AddWidget2(h.status.QWidget, 1)
	headerRow.AddWidget(refreshBtn.QWidget)

	h.recentTable = qt.NewQTableWidget2()
	configureTrackTable(h.recentTable)
	h.recentTable.OnCellDoubleClicked(func(row, _ int) {
		if row >= 0 && row < len(h.recentTracks) {
			uri := h.recentTracks[row].URI
			w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, "") })
		}
	})
	h.recentTable.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := h.recentTable.RowAt(pos.Y())
		if row >= 0 && row < len(h.recentTracks) {
			w.showTrackContextMenu(h.recentTracks[row], "", -1, h.recentTable.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	h.topTracksTab = qt.NewQTableWidget2()
	configureTrackTable(h.topTracksTab)
	h.topTracksTab.OnCellDoubleClicked(func(row, _ int) {
		if row >= 0 && row < len(h.topTracks) {
			uri := h.topTracks[row].URI
			w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, "") })
		}
	})
	h.topTracksTab.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := h.topTracksTab.RowAt(pos.Y())
		if row >= 0 && row < len(h.topTracks) {
			w.showTrackContextMenu(h.topTracks[row], "", -1, h.topTracksTab.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	h.topArtistTab = qt.NewQTableWidget2()
	configureArtistTable(h.topArtistTab)
	h.topArtistTab.OnCellDoubleClicked(func(row, _ int) {
		if row >= 0 && row < len(h.topArtists) {
			w.openArtist(h.topArtists[row].URI, true)
		}
	})

	h.tabs = qt.NewQTabWidget2()
	h.tabs.AddTab(h.recentTable.QWidget, "Recently Played")
	h.tabs.AddTab(h.topTracksTab.QWidget, "Top Tracks")
	h.tabs.AddTab(h.topArtistTab.QWidget, "Top Artists")

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddLayout(headerRow.QLayout)
	layout.AddWidget2(h.tabs.QWidget, 1)
	h.widget.SetLayout(layout.QLayout)
	return h
}

func (h *homeView) setLoading() {
	h.status.SetText("Loading…")
}

func (h *homeView) setData(data *model.HomeData) {
	h.status.SetText("")
	h.recentTracks = data.RecentlyPlayed
	h.topTracks = data.TopTracks
	h.topArtists = data.TopArtists
	h.tabs.SetTabText(0, fmt.Sprintf("Recently Played (%d)", len(h.recentTracks)))
	h.tabs.SetTabText(1, fmt.Sprintf("Top Tracks (%d)", len(h.topTracks)))
	h.tabs.SetTabText(2, fmt.Sprintf("Top Artists (%d)", len(h.topArtists)))
	fillTrackTable(h.recentTable, h.recentTracks)
	fillTrackTable(h.topTracksTab, h.topTracks)
	fillArtistTable(h.topArtistTab, h.topArtists)
	if len(h.recentTracks) == 0 && h.tabs.CurrentIndex() == 0 {
		if len(h.topTracks) > 0 {
			h.tabs.SetCurrentIndex(1)
		} else if len(h.topArtists) > 0 {
			h.tabs.SetCurrentIndex(2)
		}
	}
}

// --- Multi-Type Search View ---

type searchView struct {
	w       *Window
	widget  *qt.QWidget
	heading *qt.QLabel
	tabs    *qt.QTabWidget

	tracksTable    *qt.QTableWidget
	albumsTable    *qt.QTableWidget
	artistsTable   *qt.QTableWidget
	playlistsTable *qt.QTableWidget

	results *model.SearchResults
}

func newSearchView(w *Window) *searchView {
	s := &searchView{w: w, widget: qt.NewQWidget2()}

	s.heading = qt.NewQLabel3("Search")
	s.heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")

	s.tracksTable = qt.NewQTableWidget2()
	configureTrackTable(s.tracksTable)
	s.tracksTable.OnCellDoubleClicked(func(row, _ int) {
		if s.results != nil && row >= 0 && row < len(s.results.Tracks) {
			uri := s.results.Tracks[row].URI
			w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, "") })
		}
	})
	s.tracksTable.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := s.tracksTable.RowAt(pos.Y())
		if s.results != nil && row >= 0 && row < len(s.results.Tracks) {
			w.showTrackContextMenu(s.results.Tracks[row], "", -1, s.tracksTable.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	s.albumsTable = qt.NewQTableWidget2()
	configureAlbumTable(s.albumsTable)
	s.albumsTable.OnCellDoubleClicked(func(row, _ int) {
		if s.results != nil && row >= 0 && row < len(s.results.Albums) {
			w.openAlbum(s.results.Albums[row].URI, true)
		}
	})

	s.artistsTable = qt.NewQTableWidget2()
	configureArtistTable(s.artistsTable)
	s.artistsTable.OnCellDoubleClicked(func(row, _ int) {
		if s.results != nil && row >= 0 && row < len(s.results.Artists) {
			w.openArtist(s.results.Artists[row].URI, true)
		}
	})

	s.playlistsTable = qt.NewQTableWidget2()
	s.playlistsTable.SetColumnCount(3)
	s.playlistsTable.SetHorizontalHeaderLabels([]string{"Playlist", "Owner", "Tracks"})
	s.playlistsTable.SetEditTriggers(qt.QAbstractItemView__NoEditTriggers)
	s.playlistsTable.SetSelectionBehavior(qt.QAbstractItemView__SelectRows)
	s.playlistsTable.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	s.playlistsTable.SetAlternatingRowColors(true)
	s.playlistsTable.SetShowGrid(false)
	s.playlistsTable.VerticalHeader().SetVisible(false)
	pHdr := s.playlistsTable.HorizontalHeader()
	pHdr.SetSectionResizeMode(qt.QHeaderView__Interactive)
	pHdr.SetSectionResizeMode2(0, qt.QHeaderView__Stretch)
	pHdr.ResizeSection(1, 200)
	pHdr.SetSectionResizeMode2(2, qt.QHeaderView__ResizeToContents)
	s.playlistsTable.OnCellDoubleClicked(func(row, _ int) {
		if s.results != nil && row >= 0 && row < len(s.results.Playlists) {
			p := s.results.Playlists[row]
			w.openExternalContext(p.Name, p.URI, p.Length, true)
		}
	})

	s.tabs = qt.NewQTabWidget2()
	s.tabs.AddTab(s.tracksTable.QWidget, "Tracks")
	s.tabs.AddTab(s.albumsTable.QWidget, "Albums")
	s.tabs.AddTab(s.artistsTable.QWidget, "Artists")
	s.tabs.AddTab(s.playlistsTable.QWidget, "Playlists")

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddWidget(s.heading.QWidget)
	layout.AddWidget2(s.tabs.QWidget, 1)
	s.widget.SetLayout(layout.QLayout)
	return s
}

func (s *searchView) setSearching(query string) {
	s.heading.SetText(fmt.Sprintf("Results for “%s” — searching…", query))
	s.results = nil
	s.tracksTable.SetRowCount(0)
	s.albumsTable.SetRowCount(0)
	s.artistsTable.SetRowCount(0)
	s.playlistsTable.SetRowCount(0)
}

func (s *searchView) setResults(query string, res *model.SearchResults) {
	s.heading.SetText(fmt.Sprintf("Results for “%s”", query))
	s.results = res

	s.tabs.SetTabText(0, fmt.Sprintf("Tracks (%d)", len(res.Tracks)))
	s.tabs.SetTabText(1, fmt.Sprintf("Albums (%d)", len(res.Albums)))
	s.tabs.SetTabText(2, fmt.Sprintf("Artists (%d)", len(res.Artists)))
	s.tabs.SetTabText(3, fmt.Sprintf("Playlists (%d)", len(res.Playlists)))

	fillTrackTable(s.tracksTable, res.Tracks)
	fillAlbumTable(s.albumsTable, res.Albums)
	fillArtistTable(s.artistsTable, res.Artists)

	s.playlistsTable.SetUpdatesEnabled(false)
	s.playlistsTable.SetRowCount(len(res.Playlists))
	for row, p := range res.Playlists {
		length := ""
		if p.Length >= 0 {
			length = strconv.Itoa(p.Length)
		}
		cells := [3]string{p.Name, p.Owner, length}
		for col, text := range cells {
			if item := s.playlistsTable.Item(row, col); item != nil {
				item.SetText(text)
				continue
			}
			item := qt.NewQTableWidgetItem2(text)
			if col == 2 {
				item.SetTextAlignment2(qt.AlignRight | qt.AlignVCenter)
			}
			s.playlistsTable.SetItem(row, col, item)
		}
	}
	s.playlistsTable.SetUpdatesEnabled(true)
}

// --- Album Page ---

type albumView struct {
	w        *Window
	widget   *qt.QWidget
	cover    *qt.QLabel
	title    *qt.QLabel
	artist   *qt.QToolButton
	meta     *qt.QLabel
	playBtn  *qt.QToolButton
	saveBtn  *qt.QToolButton
	tracks   *qt.QTableWidget
	detail   *model.AlbumDetail
	saved    bool
	albumURI string
	coverURL string
}

func newAlbumView(w *Window) *albumView {
	a := &albumView{w: w, widget: qt.NewQWidget2()}

	a.cover = qt.NewQLabel2()
	a.cover.SetFixedSize2(148, 148)
	a.cover.SetAlignment(qt.AlignCenter)

	a.title = qt.NewQLabel2()
	a.title.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	a.title.SetWordWrap(true)

	a.artist = qt.NewQToolButton2()
	a.artist.SetAutoRaise(true)
	a.artist.SetStyleSheet("font-size: 11pt; font-weight: bold;")
	a.artist.OnClicked(func() {
		if a.detail != nil && len(a.detail.ArtistURIs) > 0 {
			w.openArtist(a.detail.ArtistURIs[0], true)
		}
	})

	a.meta = qt.NewQLabel2()
	a.meta.SetStyleSheet("color: palette(placeholder-text);")

	a.playBtn = qt.NewQToolButton2()
	a.playBtn.SetIcon(qt.QApplication_Style().StandardIcon(qt.QStyle__SP_MediaPlay, nil, nil))
	a.playBtn.SetText("Play")
	a.playBtn.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	a.playBtn.OnClicked(func() {
		if a.albumURI != "" {
			w.playContext(a.albumURI)
		}
	})

	a.saveBtn = qt.NewQToolButton2()
	a.saveBtn.SetText("Save album")
	a.saveBtn.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	a.saveBtn.OnClicked(a.toggleSave)

	btnRow := qt.NewQHBoxLayout2()
	btnRow.SetContentsMargins(0, 0, 0, 0)
	btnRow.AddWidget(a.playBtn.QWidget)
	btnRow.AddWidget(a.saveBtn.QWidget)
	btnRow.AddStretch()

	infoLayout := qt.NewQVBoxLayout2()
	infoLayout.SetContentsMargins(0, 0, 0, 0)
	infoLayout.AddWidget(a.title.QWidget)
	infoLayout.AddWidget(a.artist.QWidget)
	infoLayout.AddWidget(a.meta.QWidget)
	infoLayout.AddStretch()
	infoLayout.AddLayout(btnRow.QLayout)

	headerRow := qt.NewQHBoxLayout2()
	headerRow.SetContentsMargins(0, 0, 0, 8)
	headerRow.AddWidget(a.cover.QWidget)
	headerRow.AddSpacing(12)
	headerRow.AddLayout2(infoLayout.QLayout, 1)

	a.tracks = qt.NewQTableWidget2()
	configureTrackTable(a.tracks)
	a.tracks.OnCellDoubleClicked(func(row, _ int) {
		if a.detail != nil && row >= 0 && row < len(a.detail.Tracks) {
			uri := a.albumURI
			skip := a.detail.Tracks[row].URI
			w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, skip) })
		}
	})
	a.tracks.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := a.tracks.RowAt(pos.Y())
		if a.detail != nil && row >= 0 && row < len(a.detail.Tracks) {
			w.showTrackContextMenu(a.detail.Tracks[row], "", -1, a.tracks.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddLayout(headerRow.QLayout)
	layout.AddWidget2(a.tracks.QWidget, 1)
	a.widget.SetLayout(layout.QLayout)
	return a
}

func (a *albumView) setLoading(uri string) {
	a.albumURI = uri
	a.detail = nil
	a.coverURL = ""
	a.cover.Clear()
	a.title.SetText("Loading album…")
	a.artist.SetText("")
	a.meta.SetText("")
	a.saveBtn.SetEnabled(false)
	a.tracks.SetRowCount(0)
}

func (a *albumView) setDetail(detail *model.AlbumDetail, saved bool) {
	a.detail = detail
	a.albumURI = detail.URI
	a.title.SetText(detail.Name)
	a.artist.SetText(detail.ArtistNames())
	a.artist.SetVisible(detail.ArtistNames() != "")

	var totalMs int
	for _, t := range detail.Tracks {
		totalMs += t.DurationMs
	}
	parts := []string{}
	if detail.AlbumType != "" {
		parts = append(parts, titleCase(detail.AlbumType))
	}
	if detail.ReleaseDate != "" {
		parts = append(parts, detail.ReleaseDate)
	}
	parts = append(parts, fmt.Sprintf("%d tracks · %s", len(detail.Tracks), formatDuration(totalMs)))
	a.meta.SetText(strings.Join(parts, " · "))

	a.saveBtn.SetEnabled(true)
	a.setSavedUI(saved)
	fillTrackTable(a.tracks, detail.Tracks)

	if detail.CoverURL != "" {
		a.loadCover(detail.CoverURL)
	}
}

func (a *albumView) setSavedUI(saved bool) {
	a.saved = saved
	if saved {
		a.saveBtn.SetText("♥ Saved")
	} else {
		a.saveBtn.SetText("♡ Save album")
	}
}

func (a *albumView) toggleSave() {
	if a.detail == nil || (a.w.engine == nil && a.w.web == nil) {
		return
	}
	id := model.SpotifyID(a.detail.URI)
	if id == "" {
		return
	}
	want := !a.saved
	a.setSavedUI(want)
	e, web := a.w.engine, a.w.web
	uri := a.detail.URI
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var err error
		if e != nil {
			err = e.SetAlbumSaved(ctx, uri, want)
		}
		if (e == nil || err != nil) && web != nil {
			err = web.SetAlbumSaved(ctx, id, want)
		}
		mainthread.Start(func() {
			if a.w.quitting {
				return
			}
			if err != nil {
				if a.albumURI == uri {
					a.setSavedUI(!want)
				}
				a.w.reportError(err)
			}
		})
	}()
}

func (a *albumView) loadCover(url string) {
	a.coverURL = url
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, err := a.w.covers.get(ctx, url)
		if err != nil {
			return
		}
		mainthread.Start(func() {
			if a.coverURL != url || a.w.quitting {
				return
			}
			pix := qt.NewQPixmap()
			defer pix.Delete()
			if !pix.LoadFromDataWithData(data) {
				return
			}
			dpr := a.cover.DevicePixelRatioF()
			if dpr <= 0 {
				dpr = 1
			}
			px := max(int(148*dpr+0.5), 1)
			scaled := pix.Scaled3(px, px, qt.KeepAspectRatio, qt.SmoothTransformation)
			scaled.SetDevicePixelRatio(dpr)
			a.cover.SetPixmap(scaled)
		})
	}()
}

// --- Artist Page ---

type artistView struct {
	w         *Window
	widget    *qt.QWidget
	photo     *qt.QLabel
	name      *qt.QLabel
	meta      *qt.QLabel
	playBtn   *qt.QToolButton
	followBtn *qt.QToolButton
	tabs      *qt.QTabWidget
	topTracks *qt.QTableWidget
	albums    *qt.QTableWidget

	detail    *model.ArtistDetail
	followed  bool
	artistURI string
	photoURL  string
}

func newArtistView(w *Window) *artistView {
	a := &artistView{w: w, widget: qt.NewQWidget2()}

	a.photo = qt.NewQLabel2()
	a.photo.SetFixedSize2(128, 128)
	a.photo.SetAlignment(qt.AlignCenter)

	a.name = qt.NewQLabel2()
	a.name.SetStyleSheet("font-size: 18pt; font-weight: bold;")
	a.name.SetWordWrap(true)

	a.meta = qt.NewQLabel2()
	a.meta.SetStyleSheet("color: palette(placeholder-text);")
	a.meta.SetWordWrap(true)

	a.playBtn = qt.NewQToolButton2()
	a.playBtn.SetIcon(qt.QApplication_Style().StandardIcon(qt.QStyle__SP_MediaPlay, nil, nil))
	a.playBtn.SetText("Play")
	a.playBtn.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	a.playBtn.OnClicked(func() {
		if a.artistURI != "" {
			w.playContext(a.artistURI)
		}
	})

	a.followBtn = qt.NewQToolButton2()
	a.followBtn.SetText("Follow")
	a.followBtn.OnClicked(a.toggleFollow)

	btnRow := qt.NewQHBoxLayout2()
	btnRow.SetContentsMargins(0, 0, 0, 0)
	btnRow.AddWidget(a.playBtn.QWidget)
	btnRow.AddWidget(a.followBtn.QWidget)
	btnRow.AddStretch()

	infoLayout := qt.NewQVBoxLayout2()
	infoLayout.SetContentsMargins(0, 0, 0, 0)
	infoLayout.AddWidget(a.name.QWidget)
	infoLayout.AddWidget(a.meta.QWidget)
	infoLayout.AddStretch()
	infoLayout.AddLayout(btnRow.QLayout)

	headerRow := qt.NewQHBoxLayout2()
	headerRow.SetContentsMargins(0, 0, 0, 8)
	headerRow.AddWidget(a.photo.QWidget)
	headerRow.AddSpacing(12)
	headerRow.AddLayout2(infoLayout.QLayout, 1)

	a.topTracks = qt.NewQTableWidget2()
	configureTrackTable(a.topTracks)
	a.topTracks.OnCellDoubleClicked(func(row, _ int) {
		if a.detail != nil && row >= 0 && row < len(a.detail.TopTracks) {
			uri := a.detail.TopTracks[row].URI
			w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, "") })
		}
	})
	a.topTracks.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := a.topTracks.RowAt(pos.Y())
		if a.detail != nil && row >= 0 && row < len(a.detail.TopTracks) {
			w.showTrackContextMenu(a.detail.TopTracks[row], "", -1, a.topTracks.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	a.albums = qt.NewQTableWidget2()
	configureAlbumTable(a.albums)
	a.albums.OnCellDoubleClicked(func(row, _ int) {
		if a.detail != nil && row >= 0 && row < len(a.detail.Albums) {
			w.openAlbum(a.detail.Albums[row].URI, true)
		}
	})

	a.tabs = qt.NewQTabWidget2()
	a.tabs.AddTab(a.topTracks.QWidget, "Popular")
	a.tabs.AddTab(a.albums.QWidget, "Discography")

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddLayout(headerRow.QLayout)
	layout.AddWidget2(a.tabs.QWidget, 1)
	a.widget.SetLayout(layout.QLayout)
	return a
}

func (a *artistView) setLoading(uri string) {
	a.artistURI = uri
	a.detail = nil
	a.photoURL = ""
	a.photo.Clear()
	a.name.SetText("Loading artist…")
	a.meta.SetText("")
	a.followBtn.SetEnabled(false)
	a.topTracks.SetRowCount(0)
	a.albums.SetRowCount(0)
}

func (a *artistView) setDetail(detail *model.ArtistDetail, followed bool) {
	a.detail = detail
	a.artistURI = detail.URI
	a.name.SetText(detail.Name)

	parts := []string{}
	if detail.Followers > 0 {
		parts = append(parts, formatCount(detail.Followers)+" followers")
	}
	if len(detail.Genres) > 0 {
		parts = append(parts, strings.Join(detail.Genres, ", "))
	}
	a.meta.SetText(strings.Join(parts, " · "))

	a.followBtn.SetEnabled(true)
	a.setFollowedUI(followed)

	a.tabs.SetTabText(0, fmt.Sprintf("Popular (%d)", len(detail.TopTracks)))
	a.tabs.SetTabText(1, fmt.Sprintf("Discography (%d)", len(detail.Albums)))
	fillTrackTable(a.topTracks, detail.TopTracks)
	fillAlbumTable(a.albums, detail.Albums)

	if detail.ImageURL != "" {
		a.loadPhoto(detail.ImageURL, detail.Name)
	} else {
		dpr := a.photo.DevicePixelRatioF()
		if dpr <= 0 {
			dpr = 1
		}
		a.photo.SetPixmap(roundAvatar(nil, detail.Name, 128, dpr))
	}
}

func (a *artistView) setFollowedUI(followed bool) {
	a.followed = followed
	if followed {
		a.followBtn.SetText("Following")
	} else {
		a.followBtn.SetText("Follow")
	}
}

func (a *artistView) toggleFollow() {
	if a.detail == nil || (a.w.engine == nil && a.w.web == nil) {
		return
	}
	id := model.SpotifyID(a.detail.URI)
	if id == "" {
		return
	}
	want := !a.followed
	a.setFollowedUI(want)
	e, web := a.w.engine, a.w.web
	uri := a.detail.URI
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var err error
		if e != nil {
			err = e.SetArtistFollowed(ctx, uri, want)
		}
		if (e == nil || err != nil) && web != nil {
			err = web.SetArtistFollowed(ctx, id, want)
		}
		mainthread.Start(func() {
			if a.w.quitting {
				return
			}
			if err != nil {
				if a.artistURI == uri {
					a.setFollowedUI(!want)
				}
				a.w.reportError(err)
			}
		})
	}()
}

func (a *artistView) loadPhoto(url, name string) {
	a.photoURL = url
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, err := a.w.covers.get(ctx, url)
		if err != nil {
			return
		}
		mainthread.Start(func() {
			if a.photoURL != url || a.w.quitting {
				return
			}
			pix := qt.NewQPixmap()
			defer pix.Delete()
			if !pix.LoadFromDataWithData(data) {
				return
			}
			dpr := a.photo.DevicePixelRatioF()
			if dpr <= 0 {
				dpr = 1
			}
			a.photo.SetPixmap(roundAvatar(pix, name, 128, dpr))
		})
	}()
}

// --- Saved Albums & Followed Artists Library Views ---

type savedAlbumsView struct {
	w       *Window
	widget  *qt.QWidget
	heading *qt.QLabel
	table   *qt.QTableWidget
	albums  []model.Album
}

func newSavedAlbumsView(w *Window) *savedAlbumsView {
	v := &savedAlbumsView{w: w, widget: qt.NewQWidget2()}
	v.heading = qt.NewQLabel3("Saved Albums")
	v.heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	v.table = qt.NewQTableWidget2()
	configureAlbumTable(v.table)
	v.table.OnCellDoubleClicked(func(row, _ int) {
		if row >= 0 && row < len(v.albums) {
			w.openAlbum(v.albums[row].URI, true)
		}
	})

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddWidget(v.heading.QWidget)
	layout.AddWidget2(v.table.QWidget, 1)
	v.widget.SetLayout(layout.QLayout)
	return v
}

func (v *savedAlbumsView) setLoading() {
	v.heading.SetText("Saved Albums — loading…")
	v.albums = nil
	v.table.SetRowCount(0)
}

func (v *savedAlbumsView) setAlbums(albums []model.Album) {
	v.heading.SetText(fmt.Sprintf("Saved Albums (%d)", len(albums)))
	v.albums = albums
	fillAlbumTable(v.table, albums)
}

type followedArtistsView struct {
	w       *Window
	widget  *qt.QWidget
	heading *qt.QLabel
	table   *qt.QTableWidget
	artists []model.Artist
}

func newFollowedArtistsView(w *Window) *followedArtistsView {
	v := &followedArtistsView{w: w, widget: qt.NewQWidget2()}
	v.heading = qt.NewQLabel3("Followed Artists")
	v.heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	v.table = qt.NewQTableWidget2()
	configureArtistTable(v.table)
	v.table.OnCellDoubleClicked(func(row, _ int) {
		if row >= 0 && row < len(v.artists) {
			w.openArtist(v.artists[row].URI, true)
		}
	})

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddWidget(v.heading.QWidget)
	layout.AddWidget2(v.table.QWidget, 1)
	v.widget.SetLayout(layout.QLayout)
	return v
}

func (v *followedArtistsView) setLoading() {
	v.heading.SetText("Followed Artists — loading…")
	v.artists = nil
	v.table.SetRowCount(0)
}

func (v *followedArtistsView) setArtists(artists []model.Artist) {
	v.heading.SetText(fmt.Sprintf("Followed Artists (%d)", len(artists)))
	v.artists = artists
	fillArtistTable(v.table, artists)
}
