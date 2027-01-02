// Package ui is the KDE Frameworks 6 / Qt Widgets front end.
package ui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/kf6"
	"github.com/tenebraemiles/tenebraefy/internal/library"
	"github.com/tenebraemiles/tenebraefy/internal/model"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
	"github.com/tenebraemiles/tenebraefy/internal/webapi"
)

const (
	commandTimeout = 10 * time.Second
	listTimeout    = 30 * time.Second
	// tracksPollInterval is how often a context listing is requested again
	// while the engine is still resolving its metadata.
	tracksPollInterval = time.Second
	tracksPollLimit    = 120
	// tracksPollStallLimit stops polling when metadata stops advancing for
	// this many consecutive polls (for example when a playlist contains an
	// unavailable track that cannot be resolved).
	tracksPollStallLimit = 15
)

const (
	colNumber = iota
	colTitle
	colArtist
	colAlbum
	colDuration
)

type sidebarKind int

const (
	sidebarLiked sidebarKind = iota
	sidebarAlbums
	sidebarArtists
	sidebarPlaylist
)

// sidebarEntry is a row of the library sidebar.
type sidebarEntry struct {
	kind   sidebarKind
	name   string
	uri    string
	owner  string
	length int
}

type contentMode int

const (
	contentTracks contentMode = iota
	contentHome
	contentSearch
	contentAlbum
	contentArtist
	contentSavedAlbums
	contentFollowedArtists
)

type navTarget struct {
	mode   contentMode
	title  string
	uri    string
	query  string
	length int
}

type Window struct {
	log        *slog.Logger
	newEngine  func() (*engine.Engine, error)
	configDir  string
	libStore   *library.Store
	covers     *coverCache
	engine     *engine.Engine
	web        *webapi.Client
	username   string
	loginShown bool
	engineGen  int
	shuffleGen int
	repeatGen  int

	trackNotifications bool
	browseGrid         bool

	window         *qt.QMainWindow
	splitter       *qt.QSplitter
	sidebar        *qt.QListWidget
	newPlaylistBtn *qt.QToolButton
	search         *qt.QLineEdit
	banner         *kf6.MessageWidget
	heading        *qt.QLabel
	playView       *qt.QToolButton
	filter   *qt.QLineEdit
	tracks   *qt.QTableWidget
	// listing switches between tracks, empty message, browse pages, cover view, lyrics, and visualizer.
	listing *qt.QStackedWidget
	message *qt.QLabel
	empty   bool
	mode    contentMode

	homePage            *homeView
	searchPage          *searchView
	albumPage           *albumView
	artistPage          *artistView
	savedAlbumsPage     *savedAlbumsView
	followedArtistsPage *followedArtistsView

	np    *nowPlaying
	queue *queuePanel
	top   *topBar
	tray  *tray
	eq    *equalizerDialog

	quitting         bool
	shutDown         bool
	restoredSession  bool
	restoringSession bool
	restoringLayout  bool
	saveStateTimer   *qt.QTimer
	periodicSave     *qt.QTimer
	layoutSaveTimer  *qt.QTimer
	filterTimer      *qt.QTimer

	lyrics            *lyricsView
	coverView         *coverView
	visualizer        *visualizerView
	eqAction          *qt.QAction
	toggleQueueAction *qt.QAction
	songsAction       *qt.QAction
	coverAction       *qt.QAction
	lyricsAction      *qt.QAction
	visualizerAction  *qt.QAction
	login             *qt.QDialog

	themeRefreshPending bool

	entries       []sidebarEntry
	userPlaylists []model.Playlist
	// rawTracks holds the full unfiltered tracks of the active playlist/context;
	// shown holds the currently filtered/sorted slice rendered in w.tracks.
	rawTracks   []model.Track
	shown       []model.Track
	shownOrigIx []int
	contextURI  string
	contextOwn  bool
	sortCol     int
	sortDesc    bool

	// Navigation history stack.
	navHistory []navTarget
	navIdx     int
	navigating bool

	viewGen    int
	viewCancel context.CancelFunc
}

type Options struct {
	Log *slog.Logger
	// ConfigDir is where the engine stores its state; logging out clears the
	// credentials stored there.
	ConfigDir string
	// CacheDir is where the audio and library disk caches are stored.
	CacheDir  string
	NewEngine func() (*engine.Engine, error)
}

func NewWindow(opts Options) *Window {
	var libStore *library.Store
	if opts.CacheDir != "" {
		libStore = library.NewStore(filepath.Join(opts.CacheDir, "library"))
	}

	w := &Window{
		log:       opts.Log,
		newEngine: opts.NewEngine,
		configDir: opts.ConfigDir,
		libStore:  libStore,
		covers:    newCoverCacheWithDir(opts.CacheDir),
		navIdx:    -1,
		sortCol:   colNumber,
	}

	w.window = qt.NewQMainWindow2()
	w.window.SetWindowTitle("Tenebraefy")
	w.window.Resize(1400, 780)

	// Space toggles play/pause whenever focus is not in a text input.
	// MIQT requires virtual overrides on the directly constructed concrete type,
	// not on an embedded *qt.QWidget.
	type keyPressOverrider interface {
		OnKeyPressEvent(func(super func(*qt.QKeyEvent), event *qt.QKeyEvent))
	}
	installSpaceHandler := func(widget keyPressOverrider) {
		widget.OnKeyPressEvent(func(super func(*qt.QKeyEvent), event *qt.QKeyEvent) {
			if event.Key() == int(qt.Key_Space) && event.Modifiers() == qt.NoModifier {
				focused := qt.QApplication_FocusWidget()
				if focused == nil || (!focused.QObject.Inherits("QLineEdit") && !focused.QObject.Inherits("QAbstractSpinBox")) {
					event.Accept()
					w.playPause()
					return
				}
			}
			super(event)
		})
	}
	installSpaceHandler(w.window)

	// --- Sidebar ---
	sidebarBox := qt.NewQWidget2()
	sidebarLayout := qt.NewQVBoxLayout2()
	sidebarLayout.SetContentsMargins(0, 0, 0, 0)

	sidebarHeader := qt.NewQHBoxLayout2()
	sidebarHeader.SetContentsMargins(6, 4, 6, 2)
	libLabel := qt.NewQLabel3("Library")
	libLabel.SetStyleSheet("font-weight: bold;")
	w.newPlaylistBtn = qt.NewQToolButton2()
	setThemeIcon(w.newPlaylistBtn, "list-add", "+")
	w.newPlaylistBtn.SetToolTip("Create new playlist")
	w.newPlaylistBtn.SetAutoRaise(true)
	w.newPlaylistBtn.OnClicked(w.createPlaylist)
	sidebarHeader.AddWidget2(libLabel.QWidget, 1)
	sidebarHeader.AddWidget(w.newPlaylistBtn.QWidget)

	w.sidebar = qt.NewQListWidget2()
	w.sidebar.SetContextMenuPolicy(qt.CustomContextMenu)
	installSpaceHandler(w.sidebar)
	w.sidebar.OnCurrentRowChanged(func(row int) {
		if !w.navigating {
			w.openSidebarEntry(row, true)
		}
	})
	w.sidebar.OnItemClicked(func(item *qt.QListWidgetItem) {
		row := w.sidebar.Row(item)
		if row < 0 || row >= len(w.entries) {
			return
		}
		entry := w.entries[row]
		if w.songsAction != nil && !w.songsAction.IsChecked() {
			w.songsAction.SetChecked(true)
		}
		if entry.kind == sidebarPlaylist || entry.kind == sidebarLiked {
			if w.mode != contentTracks || w.contextURI != entry.uri {
				w.openSidebarEntry(row, true)
			}
		} else {
			w.openSidebarEntry(row, true)
		}
	})
	w.sidebar.OnItemDoubleClicked(func(item *qt.QListWidgetItem) {
		w.playSidebarEntry(w.sidebar.Row(item))
	})
	w.sidebar.OnCustomContextMenuRequested(w.showSidebarContextMenu)

	sidebarLayout.AddLayout(sidebarHeader.QLayout)
	sidebarLayout.AddWidget2(w.sidebar.QWidget, 1)
	sidebarBox.SetLayout(sidebarLayout.QLayout)

	// --- Search & Main Content ---
	w.search = qt.NewQLineEdit2()
	w.search.SetPlaceholderText("Search songs, albums, artists, playlists… (Ctrl+L)")
	w.search.SetClearButtonEnabled(true)
	w.search.OnReturnPressed(w.runSearch)

	w.heading = qt.NewQLabel2()
	w.heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")

	w.filterTimer = qt.NewQTimer2(w.window.QObject)
	w.filterTimer.SetSingleShot(true)
	w.filterTimer.OnTimeout(w.applyFilterAndSort)

	w.filter = qt.NewQLineEdit2()
	w.filter.SetPlaceholderText("Filter tracks… (Ctrl+F)")
	w.filter.SetClearButtonEnabled(true)
	w.filter.SetMaximumWidth(260)
	w.filter.OnTextChanged(func(text string) {
		if text == "" {
			w.filterTimer.Stop()
			w.applyFilterAndSort()
			return
		}
		w.filterTimer.Start(90)
	})
	w.filter.SetVisible(false)

	w.tracks = qt.NewQTableWidget2()
	configureTrackTable(w.tracks)
	installSpaceHandler(w.tracks)
	header := w.tracks.HorizontalHeader()
	header.SetSortIndicatorShown(true)
	header.SetSortIndicator(colNumber, qt.AscendingOrder)
	header.OnSectionClicked(w.toggleSortColumn)
	header.OnSectionResized(func(int, int, int) { w.scheduleSaveLayout() })
	w.tracks.OnCellDoubleClicked(func(row, _ int) { w.playRow(row) })
	w.tracks.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		row := w.tracks.RowAt(pos.Y())
		if row >= 0 && row < len(w.shown) {
			origPos := -1
			if w.contextOwn && row < len(w.shownOrigIx) {
				origPos = w.shownOrigIx[row]
			}
			w.showTrackContextMenu(w.shown[row], w.contextURI, origPos, w.tracks.Viewport().MapToGlobalWithQPoint(pos))
		}
	})

	right := qt.NewQWidget2()
	rightLayout := qt.NewQVBoxLayout2()
	rightLayout.AddWidget(w.search.QWidget)

	// Native KDE animated KMessageWidget banner for transient warnings/errors.
	w.banner = kf6.NewMessageWidget(right, rightLayout.QBoxLayout, -1)

	w.playView = qt.NewQToolButton2()
	if ic := uiIcon("media-playback-start"); ic != nil && !ic.IsNull() {
		w.playView.SetIcon(ic)
	}
	playIconSize := qt.NewQSize2(24, 24)
	w.playView.SetIconSize(playIconSize)
	playIconSize.Delete()
	w.playView.SetText("Play")
	w.playView.SetToolTip("Play this playlist from the start, shuffled if shuffle is on")
	w.playView.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	w.playView.OnClicked(w.playShown)
	w.playView.SetVisible(false)

	headingRow := qt.NewQHBoxLayout2()
	headingRow.AddWidget(w.playView.QWidget)
	headingRow.AddWidget2(w.heading.QWidget, 1)
	headingRow.AddWidget(w.filter.QWidget)
	rightLayout.AddLayout(headingRow.QLayout)

	w.message = qt.NewQLabel2()
	w.message.SetAlignment(qt.AlignCenter)
	w.message.SetWordWrap(true)
	w.message.SetStyleSheet("font-size: 12pt; color: palette(placeholder-text); padding: 24px;")

	w.listing = qt.NewQStackedWidget2()
	w.listing.AddWidget(w.tracks.QWidget)
	w.listing.AddWidget(w.message.QWidget)
	w.lyrics = newLyricsView(w)
	w.listing.AddWidget(w.lyrics.widget)
	w.coverView = newCoverView(w)
	w.listing.AddWidget(w.coverView.widget)
	w.visualizer = newVisualizerView(w)
	w.listing.AddWidget(w.visualizer.widget)

	w.homePage = newHomeView(w)
	w.listing.AddWidget(w.homePage.widget)
	w.searchPage = newSearchView(w)
	w.listing.AddWidget(w.searchPage.widget)
	w.albumPage = newAlbumView(w)
	w.listing.AddWidget(w.albumPage.widget)
	w.artistPage = newArtistView(w)
	w.listing.AddWidget(w.artistPage.widget)
	w.savedAlbumsPage = newSavedAlbumsView(w)
	w.listing.AddWidget(w.savedAlbumsPage.widget)
	w.followedArtistsPage = newFollowedArtistsView(w)
	w.listing.AddWidget(w.followedArtistsPage.widget)

	sidebarBox.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		w.alignBottomBar()
	})
	rightLayout.AddWidget2(w.listing.QWidget, 1)
	right.SetLayout(rightLayout.QLayout)

	w.splitter = qt.NewQSplitter3(qt.Horizontal)
	w.splitter.AddWidget(sidebarBox)
	w.splitter.AddWidget(right)
	w.splitter.SetStretchFactor(1, 1)
	w.splitter.SetSizes([]int{250, 860})
	w.splitter.OnSplitterMoved(func(int, int) { w.scheduleSaveLayout() })

	w.np = newNowPlaying(w)

	central := qt.NewQWidget2()
	layout := qt.NewQVBoxLayout2()
	layout.AddWidget2(w.splitter.QWidget, 1)
	layout.AddWidget(w.np.widget)
	central.SetLayout(layout.QLayout)
	w.window.SetCentralWidget(central)

	// --- Top Bar & KDE Menu ---
	w.top = newTopBar()
	w.top.home.OnClicked(func() { w.openHome(true) })
	w.window.SetMenuWidget(w.top.widget)
	menu := w.top.menu

	add := func(action *qt.QAction) *qt.QAction {
		menu.QWidget.AddAction(action)
		w.window.QWidget.AddAction(action)
		return action
	}
	newAction := func(text, shortcut string, triggered func()) *qt.QAction {
		action := qt.NewQAction2(text)
		if shortcut != "" {
			seq := qt.NewQKeySequence2(shortcut)
			action.SetShortcut(seq)
			seq.Delete()
		}
		if triggered != nil {
			action.OnTriggered(triggered)
		}
		return add(action)
	}
	addShortcut := func(shortcut string, triggered func()) {
		seq := qt.NewQKeySequence2(shortcut)
		sc := qt.NewQShortcut2(seq, w.window.QObject)
		seq.Delete()
		sc.OnActivated(triggered)
	}

	settingsAction := newAction("&Settings…", "Ctrl+,", w.showSettings)
	settingsAction.SetMenuRole(qt.QAction__PreferencesRole)
	w.eqAction = newAction("&Equalizer…", "Ctrl+E", w.showEqualizer)
	if ic := uiIcon("view-media-equalizer"); ic != nil && !ic.IsNull() {
		w.eqAction.SetIcon(ic)
	}
	// Native KDE Color Scheme selector submenu (Breeze, Breeze Dark, Plasma schemes)
	// or Windows Dark / Light / System Default submenu.
	kf6.AddColorSchemeMenu(menu, w.window.QObject)
	kf6.SetColorSchemeCallback(w.saveColorScheme)
	menu.AddSeparator()

	w.queue = newQueuePanel(w)
	w.window.AddDockWidget(qt.RightDockWidgetArea, w.queue.dock)
	w.toggleQueueAction = add(w.queue.dock.ToggleViewAction())
	if icon := uiIcon("view-media-playlist"); icon != nil && !icon.IsNull() {
		w.toggleQueueAction.SetIcon(icon)
	}
	w.toggleQueueAction.SetToolTip("Show or hide the tracks playing next")
	w.np.queue.SetDefaultAction(w.toggleQueueAction)

	menu.AddSeparator()

	views := qt.NewQActionGroup(w.window.QObject)
	views.SetExclusive(true)
	viewAction := func(text, shortcut, tip, iconName string, button *qt.QToolButton) *qt.QAction {
		action := newAction(text, shortcut, nil)
		action.SetCheckable(true)
		action.SetToolTip(tip)
		if icon := uiIcon(iconName); icon != nil && !icon.IsNull() {
			action.SetIcon(icon)
		}
		views.AddAction(action)
		button.SetDefaultAction(action)
		return action
	}
	w.songsAction = viewAction("&Browse", "Ctrl+1", "Show the library, search or browse view",
		"view-list-details", w.np.songs)
	w.coverAction = viewAction("Album &cover", "Ctrl+2", "Show the album cover of the playing song",
		"media-album-cover", w.np.coverView)
	w.lyricsAction = viewAction("&Lyrics", "Ctrl+3", "Show the lyrics of the playing song",
		"view-media-lyrics", w.np.lyrics)
	w.visualizerAction = viewAction("&Visualizer", "Ctrl+4", "Show the live audio spectrum visualizer",
		"view-media-visualizer", w.np.visualizer)
	w.songsAction.SetChecked(true)
	for _, action := range []*qt.QAction{w.songsAction, w.coverAction, w.lyricsAction, w.visualizerAction} {
		action.OnToggled(func(checked bool) {
			if checked {
				w.applyView()
			}
		})
	}
	menu.AddSeparator()

	newAction("&New Playlist…", "Ctrl+N", w.createPlaylist)
	newAction("&Reconnect", "", func() { w.restartEngine(false) })
	newAction("&Log out", "", func() { w.restartEngine(true) })
	menu.AddSeparator()

	newAction("&About Tenebraefy", "", func() { kf6.ShowAboutDialog(w.window.QWidget) })
	menu.AddSeparator()

	exit := newAction("E&xit", "Ctrl+Q", w.quit)
	exit.SetMenuRole(qt.QAction__QuitRole)

	// Playback & navigation keyboard shortcuts.
	addShortcut("Ctrl+Right", func() { w.command((*engine.Engine).Next) })
	addShortcut("Ctrl+Left", func() { w.command((*engine.Engine).Prev) })
	addShortcut("Ctrl+Up", func() { w.np.adjustVolume(5) })
	addShortcut("Ctrl+Down", func() { w.np.adjustVolume(-5) })
	addShortcut("Ctrl+L", func() {
		w.search.SetFocus()
		w.search.SelectAll()
	})
	addShortcut("Ctrl+F", func() {
		if w.filter.IsVisible() {
			w.filter.SetFocus()
			w.filter.SelectAll()
		} else {
			w.search.SetFocus()
			w.search.SelectAll()
		}
	})
	addShortcut("Ctrl+S", func() {
		w.np.shuffle.SetChecked(!w.np.shuffle.IsChecked())
		w.setShuffle(w.np.shuffle.IsChecked())
	})
	addShortcut("Ctrl+R", w.np.cycleRepeat)
	addShortcut("Alt+Left", w.navBack)
	addShortcut("Alt+Right", w.navForward)
	addShortcut("Alt+Home", func() { w.openHome(true) })

	w.tray = newTray(w)
	prefs, prefsErr := settings.Load(w.configDir)
	w.eq = newEqualizerDialog(w, prefs.Equalizer)
	w.np.eq.SetChecked(prefs.Equalizer.Enabled)
	if prefsErr == nil {
		w.tray.setEnabled(prefs.MinimizeToTray)
		w.trackNotifications = prefs.TrackNotifications
		w.setBrowseGrid(prefs.BrowseGridView, false)
		w.visualizer.setModeKey(prefs.VisualizerMode)
		w.restoreLayout(prefs)
	}

	// Show Home by default, populated with cached library, profile, and
	// paused playback session immediately while Spotify connects.
	w.mode = contentHome
	w.updateListing()
	if w.libStore != nil {
		if lastUser := w.libStore.LastUser(); lastUser != "" {
			if name, avatar, ok := w.libStore.Profile(lastUser); ok {
				if name == "" {
					name = lastUser
				}
				w.top.setProfile(name, avatar)
			}
			if cachedPlaylists, ok := w.libStore.Playlists(lastUser); ok {
				w.username = lastUser
				w.setLibrary(lastUser, cachedPlaylists, false)
			}
			if recent := w.libStore.RecentTracks(lastUser); len(recent) > 0 {
				w.homePage.setData(&model.HomeData{RecentlyPlayed: recent})
			}
			w.homePage.setLoading()

			if sess, ok := w.libStore.PlaybackSession(lastUser); ok {
				w.applySavedPlaybackPreview(sess)
			}
		}
	}

	w.saveStateTimer = qt.NewQTimer2(w.window.QObject)
	w.saveStateTimer.SetSingleShot(true)
	w.saveStateTimer.OnTimeout(func() { w.savePlaybackSession(false) })

	w.layoutSaveTimer = qt.NewQTimer2(w.window.QObject)
	w.layoutSaveTimer.SetSingleShot(true)
	w.layoutSaveTimer.OnTimeout(w.saveLayout)

	w.periodicSave = qt.NewQTimer2(w.window.QObject)
	w.periodicSave.SetInterval(10_000)
	w.periodicSave.OnTimeout(func() {
		if w.np.playing {
			w.savePlaybackSession(false)
		}
	})
	w.periodicSave.Start2()

	qt.QGuiApplication_SetQuitOnLastWindowClosed(false)

	w.window.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		w.scheduleSaveLayout()
	})
	w.window.OnMoveEvent(func(super func(*qt.QMoveEvent), event *qt.QMoveEvent) {
		super(event)
		w.scheduleSaveLayout()
	})

	w.window.OnChangeEvent(func(super func(*qt.QEvent), event *qt.QEvent) {
		super(event)
		switch event.Type() {
		case qt.QEvent__WindowStateChange:
			w.tray.handleWindowStateChange()
			winVisible := !w.window.IsMinimized() && w.window.IsVisible()
			if w.visualizer != nil {
				w.visualizer.setWindowVisible(winVisible)
			}
			if w.queue != nil {
				w.queue.setWindowVisible(winVisible)
			}
		case qt.QEvent__ThemeChange:
			kf6.SyncSystemColorScheme()
			if !w.themeRefreshPending && !w.quitting {
				w.themeRefreshPending = true
				mainthread.Start(func() {
					w.themeRefreshPending = false
					if !w.quitting {
						w.refreshTheme()
					}
				})
			}
		case qt.QEvent__ApplicationPaletteChange, qt.QEvent__PaletteChange,
			qt.QEvent__StyleChange:
			if !w.themeRefreshPending && !w.quitting {
				w.themeRefreshPending = true
				mainthread.Start(func() {
					w.themeRefreshPending = false
					if !w.quitting {
						w.refreshTheme()
					}
				})
			}
		}
	})

	w.window.OnCloseEvent(func(super func(*qt.QCloseEvent), event *qt.QCloseEvent) {
		if w.tray.enabled && !w.quitting {
			event.Ignore()
			w.tray.hideWindow()
			return
		}

		w.shutdown()
		super(event)
		qt.QCoreApplication_Quit()
	})

	return w
}

// Activate raises and focuses the main window (used by KDBusService when a
// second instance is launched).
func (w *Window) Activate() {
	mainthread.Start(func() {
		if !w.quitting {
			w.tray.restore()
		}
	})
}

// refreshTheme re-renders drawn fallback icons and theme-dependent brushes
// after a color scheme, palette, or style change (e.g., Dark/Light toggle on
// Windows 11).
func (w *Window) refreshTheme() {
	qt.QPixmapCache_Clear()
	setThemeIcon(w.newPlaylistBtn, "list-add", "+")
	if ic := uiIcon("media-playback-start"); ic != nil && !ic.IsNull() {
		w.playView.SetIcon(ic)
	}
	if ic := uiIcon("view-media-playlist"); ic != nil && !ic.IsNull() {
		w.toggleQueueAction.SetIcon(ic)
	}
	if w.eqAction != nil {
		if ic := uiIcon("view-media-equalizer"); ic != nil && !ic.IsNull() {
			w.eqAction.SetIcon(ic)
		}
	}
	if ic := uiIcon("view-list-details"); ic != nil && !ic.IsNull() {
		w.songsAction.SetIcon(ic)
	}
	if ic := uiIcon("media-album-cover"); ic != nil && !ic.IsNull() {
		w.coverAction.SetIcon(ic)
	}
	if ic := uiIcon("view-media-lyrics"); ic != nil && !ic.IsNull() {
		w.lyricsAction.SetIcon(ic)
	}
	if w.visualizerAction != nil {
		if ic := uiIcon("view-media-visualizer"); ic != nil && !ic.IsNull() {
			w.visualizerAction.SetIcon(ic)
		}
	}
	w.top.refreshIcons()
	w.np.refreshIcons()
	w.refreshSidebarIcons()
	w.homePage.refreshIcons()
	w.searchPage.refreshIcons()
	w.albumPage.refreshIcons()
	w.artistPage.refreshIcons()
	w.savedAlbumsPage.refreshIcons()
	w.followedArtistsPage.refreshIcons()
	w.lyrics.refreshTheme()
	if w.visualizer != nil {
		w.visualizer.refreshTheme()
	}
	w.queue.refreshTheme()
	if w.tray != nil {
		w.tray.refreshTheme()
	}
	if w.eq != nil {
		w.eq.refreshTheme()
	}
	// Force immediate repaint of all visible widgets and top-level windows so
	// buttons and controls update immediately without waiting for mouse hover.
	for _, widget := range qt.QApplication_AllWidgets() {
		if widget != nil && widget.IsVisible() {
			widget.Update()
		}
	}
	for _, top := range qt.QApplication_TopLevelWidgets() {
		if top != nil && top.IsWindow() && top.IsVisible() {
			top.Repaint()
		}
	}
}

func (w *Window) showEqualizer() {
	if w.eq != nil {
		w.eq.show()
	}
}

func (w *Window) restoreLayout(prefs settings.Settings) {
	w.restoringLayout = true
	defer func() { w.restoringLayout = false }()

	if prefs.ColorScheme != "" {
		kf6.ApplyColorScheme(prefs.ColorScheme)
		w.refreshTheme()
	}
	if prefs.WindowGeometry != "" {
		if data, err := base64.StdEncoding.DecodeString(prefs.WindowGeometry); err == nil && len(data) > 0 {
			w.window.RestoreGeometry(data)
		}
	}
	if prefs.WindowState != "" {
		if data, err := base64.StdEncoding.DecodeString(prefs.WindowState); err == nil && len(data) > 0 {
			w.window.RestoreState(data)
		}
	}
	if len(prefs.SplitterSizes) == 2 && prefs.SplitterSizes[0] > 0 && prefs.SplitterSizes[1] > 0 {
		w.splitter.SetSizes(prefs.SplitterSizes)
	}
	if len(prefs.TrackColWidths) >= 4 {
		header := w.tracks.HorizontalHeader()
		if prefs.TrackColWidths[colArtist] >= 40 {
			header.ResizeSection(colArtist, prefs.TrackColWidths[colArtist])
		}
		if prefs.TrackColWidths[colAlbum] >= 40 {
			header.ResizeSection(colAlbum, prefs.TrackColWidths[colAlbum])
		}
	}
	w.queue.applyColumnWidths(prefs.QueueColWidths)
}

func (w *Window) scheduleSaveLayout() {
	if w.quitting || w.restoringLayout || w.layoutSaveTimer == nil {
		return
	}
	w.layoutSaveTimer.Start(500)
}

func (w *Window) saveLayout() {
	if w.configDir == "" || w.window == nil || w.splitter == nil {
		return
	}
	if w.layoutSaveTimer != nil {
		w.layoutSaveTimer.Stop()
	}
	prefs, err := settings.Load(w.configDir)
	if err != nil {
		return
	}
	if geom := w.window.SaveGeometry(); len(geom) > 0 {
		prefs.WindowGeometry = base64.StdEncoding.EncodeToString(geom)
	}
	if state := w.window.SaveState(); len(state) > 0 {
		prefs.WindowState = base64.StdEncoding.EncodeToString(state)
	}
	if sizes := w.splitter.Sizes(); len(sizes) == 2 && sizes[0] > 0 && sizes[1] > 0 {
		prefs.SplitterSizes = sizes
	}
	header := w.tracks.HorizontalHeader()
	prefs.TrackColWidths = []int{
		header.SectionSize(colNumber),
		header.SectionSize(colTitle),
		header.SectionSize(colArtist),
		header.SectionSize(colAlbum),
		header.SectionSize(colDuration),
	}
	prefs.QueueColWidths = w.queue.columnWidths()
	if err := settings.Save(w.configDir, prefs); err != nil {
		w.log.Warn("saving window layout", "error", err)
	}
}

func (w *Window) saveColorScheme(scheme string) {
	if w.restoringLayout || w.configDir == "" {
		return
	}
	prefs, err := settings.Load(w.configDir)
	if err != nil {
		return
	}
	if prefs.ColorScheme == scheme {
		return
	}
	prefs.ColorScheme = scheme
	if err := settings.Save(w.configDir, prefs); err != nil {
		w.log.Warn("saving color scheme", "error", err)
	}
}

func (w *Window) refreshSidebarIcons() {
	for i, entry := range w.entries {
		item := w.sidebar.Item(i)
		if item == nil {
			continue
		}
		var name string
		switch entry.kind {
		case sidebarLiked:
			name = "emblem-favorite"
		case sidebarAlbums:
			name = "media-optical"
		case sidebarArtists:
			name = "view-media-artist"
		case sidebarPlaylist:
			name = "view-media-playlist"
		}
		if ic := uiIcon(name); ic != nil && !ic.IsNull() {
			item.SetIcon(ic)
		}
	}
}

func (w *Window) shutdown() {
	if w.shutDown {
		return
	}
	w.shutDown = true
	w.quitting = true
	w.saveStateTimer.Stop()
	w.periodicSave.Stop()
	if w.layoutSaveTimer != nil {
		w.layoutSaveTimer.Stop()
	}
	if w.filterTimer != nil {
		w.filterTimer.Stop()
	}
	w.saveLayout()
	if w.eq != nil {
		w.eq.persist()
		w.eq.dlg.Hide()
	}
	w.savePlaybackSession(true)
	w.engineGen++
	w.cancelViewPoll()
	w.queue.stop()
	w.lyrics.stop()
	if w.visualizer != nil {
		w.visualizer.close()
	}
	w.coverView.hide()
	w.np.stopTimers()
	w.tray.hide()

	e := w.engine
	w.engine = nil
	w.closeLogin()
	w.window.Hide()
	if e != nil {
		e.Close()
	}
}

func (w *Window) quit() {
	w.quitting = true
	if w.window.IsVisible() {
		w.window.Close()
		return
	}
	w.shutdown()
	qt.QCoreApplication_Quit()
}

func (w *Window) Show() {
	w.window.Show()
	kf6.SyncWindowTitleBar(w.window.QWidget)
	w.startEngine()
}

func (w *Window) status(msg string) {
	w.window.StatusBar().ShowMessage(msg)
}

func (w *Window) statusFor(msg string, d time.Duration) {
	w.window.StatusBar().ShowMessage2(msg, int(d.Milliseconds()))
}

func (w *Window) cancelViewPoll() {
	w.viewGen++
	if w.viewCancel != nil {
		w.viewCancel()
		w.viewCancel = nil
	}
}

// --- Engine lifecycle ---

func (w *Window) startEngine() {
	if w.quitting {
		return
	}
	e, err := w.newEngine()
	if err != nil {
		w.status("Failed to start the playback engine")
		w.banner.Show(kf6.MessageError, "Failed to start the playback engine: "+err.Error())
		return
	}

	w.engineGen++
	w.engine = e
	w.web = webapi.New(e.Token)
	w.loginShown = false
	w.lyrics.resetSession()
	if w.visualizer != nil {
		w.visualizer.syncEngineActive()
	}
	w.banner.Hide()
	w.status("Connecting to Spotify…")
	e.Start()

	go func() {
		for {
			select {
			case ev := <-e.Events():
				mainthread.Start(func() {
					if w.engine == e && !w.quitting {
						w.handleEvent(ev)
					}
				})
			case auth := <-e.AuthCodes():
				mainthread.Start(func() {
					if w.engine == e && !w.quitting {
						w.handleAuthCode(auth)
					}
				})
			case <-e.Done():
				mainthread.Start(func() {
					if w.engine == e && !w.quitting {
						w.engineStopped(e.Err())
					}
				})
				return
			}
		}
	}()
}

func (w *Window) restartEngine(logOut bool) {
	if !logOut {
		w.savePlaybackSession(true)
	}
	w.restoredSession = false
	w.restoringSession = false
	w.engineGen++
	gen := w.engineGen
	old := w.engine
	w.engine = nil
	w.web = nil
	w.closeLogin()
	if logOut {
		w.username = ""
		if w.libStore != nil {
			_ = w.libStore.SetLastUser("")
		}
		w.resetLibrary()
	}
	w.np.clear()
	w.np.shuffle.SetChecked(false)
	w.np.setRepeat(false, false)
	w.syncTrackViews()
	w.queue.stop()
	w.queue.show(nil)
	if logOut {
		w.top.setProfile("", nil)
	}
	w.status("Disconnecting…")

	go func() {
		if old != nil {
			old.Close()
		}

		var err error
		if logOut {
			err = engine.ForgetCredentials(w.configDir)
		}

		mainthread.Start(func() {
			if w.quitting || w.engineGen != gen {
				return
			}
			if err != nil {
				w.banner.Show(kf6.MessageError, "Failed to log out: "+err.Error())
			}
			w.startEngine()
		})
	}()
}

func (w *Window) engineStopped(err error) {
	w.engine = nil
	w.web = nil
	w.cancelViewPoll()
	w.closeLogin()
	w.np.clear()
	w.np.shuffle.SetChecked(false)
	w.np.setRepeat(false, false)
	w.syncTrackViews()
	w.queue.stop()
	w.queue.show(nil)

	msg := "The playback engine stopped. Use Account → Reconnect to try again."
	if err != nil {
		msg = "The playback engine stopped: " + err.Error() + " — Use Account → Reconnect to try again."
	}
	w.status("Disconnected")
	w.banner.Show(kf6.MessageWarning, msg)
}

func (w *Window) syncTrackViews() {
	w.tray.setTrack(w.np.track)
	if w.lyricsAction != nil && w.lyricsAction.IsChecked() {
		w.lyrics.show(w.np.track)
	}
	if w.coverAction != nil && w.coverAction.IsChecked() {
		w.coverView.show(w.np.track)
	}
	if w.visualizerAction != nil && w.visualizerAction.IsChecked() {
		w.visualizer.show(w.np.track)
	}
	w.lyrics.syncTimer()
}

func (w *Window) handleEvent(ev *daemon.ApiEvent) {
	switch ev.Type {
	case daemon.ApiEventTypePlaybackReady:
		w.closeLogin()
		w.banner.Hide()
		w.status("Connected")
		w.loadLibrary()
		if prefs, err := settings.Load(w.configDir); err == nil {
			w.applyStreamQuality(prefs.Bitrate)
		}
	case daemon.ApiEventTypePlaybackError:
		if data, ok := ev.Data.(daemon.ApiEventDataPlaybackError); ok {
			w.banner.Show(kf6.MessageWarning, "Playback error: "+data.Message)
		}
	}
	w.np.handleEvent(ev)

	switch ev.Type {
	case daemon.ApiEventTypeMetadata:
		w.restoringSession = false
		w.syncTrackViews()
		if w.np.track.URI != "" {
			w.queue.setCurrentTrack(w.np.track)
		}
		if w.libStore != nil && w.username != "" && w.np.track.URI != "" {
			store, user, tr := w.libStore, w.username, w.np.track
			go func() { _ = store.RecordRecentTrack(user, tr) }()
		}
		w.scheduleSavePlaybackSession()
	case daemon.ApiEventTypeStopped:
		w.syncTrackViews()
	case daemon.ApiEventTypePlaying:
		w.lyrics.syncTimer()
	case daemon.ApiEventTypePaused, daemon.ApiEventTypeNotPlaying:
		w.lyrics.syncTimer()
		w.scheduleSavePlaybackSession()
	case daemon.ApiEventTypeSeek:
		w.lyrics.follow()
		w.scheduleSavePlaybackSession()
	case daemon.ApiEventTypeShuffleContext, daemon.ApiEventTypeRepeatTrack, daemon.ApiEventTypeRepeatContext:
		w.scheduleSavePlaybackSession()
	}

	switch ev.Type {
	case daemon.ApiEventTypeInactive, daemon.ApiEventTypeStopped:
		w.refreshStatus()
	}

	switch ev.Type {
	case daemon.ApiEventTypePlaybackReady, daemon.ApiEventTypeMetadata,
		daemon.ApiEventTypeQueue, daemon.ApiEventTypeStopped,
		daemon.ApiEventTypeShuffleContext, daemon.ApiEventTypeInactive:
		w.queue.refresh()
	}
}

func (w *Window) setShuffle(on bool) {
	e := w.engine
	if e == nil {
		w.np.shuffle.SetChecked(false)
		return
	}
	w.shuffleGen++
	gen := w.shuffleGen

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		err := e.SetShuffle(ctx, on)
		var status *daemon.ApiStatus
		if err == nil {
			status, err = e.Status(ctx)
		}

		mainthread.Start(func() {
			if w.engine != e || w.shuffleGen != gen || w.quitting {
				return
			}
			if err != nil {
				w.np.shuffle.SetChecked(!on)
				w.reportError(err)
				return
			}
			w.np.shuffle.SetChecked(status.ShuffleContext)
		})
	}()
}

func (w *Window) setRepeat(mode engine.RepeatMode) {
	e := w.engine
	if e == nil {
		w.np.setRepeat(false, false)
		return
	}
	w.repeatGen++
	gen := w.repeatGen

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		if err := e.SetRepeat(ctx, mode); err != nil {
			mainthread.Start(func() {
				if w.engine != e || w.repeatGen != gen || w.quitting {
					return
				}
				w.reportError(err)
				if errors.Is(err, daemon.ErrNoSession) {
					w.np.setRepeat(false, false)
				} else {
					w.refreshStatus()
				}
			})
		}
	}()
}

func (w *Window) handleAuthCode(auth *daemon.ApiDeviceAuth) {
	if auth == nil {
		w.closeLogin()
		return
	}

	w.closeLogin()
	w.status("Waiting for you to log in…")

	safeURL := isSafeHTTPSURL(auth.Url)
	escapedURL := html.EscapeString(auth.Url)
	escapedCode := html.EscapeString(auth.Code)
	var text string
	if safeURL {
		text = fmt.Sprintf(
			`<p>To log in, open <a href="%[1]s">%[1]s</a> and approve Tenebraefy.</p>`+
				`<p>If asked for a code, enter:</p><p style="font-size: 20pt; font-weight: bold;">%[2]s</p>`,
			escapedURL, escapedCode)
	} else {
		text = fmt.Sprintf(
			`<p>To log in, open %[1]s and approve Tenebraefy.</p>`+
				`<p>If asked for a code, enter:</p><p style="font-size: 20pt; font-weight: bold;">%[2]s</p>`,
			escapedURL, escapedCode)
	}

	label := qt.NewQLabel3(text)
	label.SetWordWrap(true)
	label.SetOpenExternalLinks(safeURL)
	label.SetTextInteractionFlags(qt.TextBrowserInteraction)

	authURL := auth.Url
	openURL := func() {
		if !isSafeHTTPSURL(authURL) {
			return
		}
		u := qt.NewQUrl3(authURL)
		qt.QDesktopServices_OpenUrl(u)
		u.Delete()
	}

	open := qt.NewQPushButton3("Open browser")
	open.SetEnabled(safeURL)
	open.OnClicked(openURL)

	layout := qt.NewQVBoxLayout2()
	layout.AddWidget(label.QWidget)
	layout.AddWidget(open.QWidget)

	w.login = qt.NewQDialog(w.window.QWidget)
	w.login.SetWindowTitle("Log in to Spotify")
	w.login.SetLayout(layout.QLayout)
	w.login.SetMinimumWidth(460)
	w.login.Show()

	if !w.loginShown {
		w.loginShown = true
		openURL()
	}
}

func isSafeHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func (w *Window) closeLogin() {
	if w.login != nil {
		w.login.Close()
		w.login.DeleteLater()
		w.login = nil
	}
}

func (w *Window) command(fn func(*engine.Engine, context.Context) error) {
	e := w.engine
	if e == nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		if err := fn(e, ctx); err != nil {
			mainthread.Start(func() {
				if w.engine == e && !w.quitting {
					w.reportError(err)
				}
			})
		}
	}()
}

func (w *Window) reportError(err error) {
	w.log.Warn("request failed", "error", err)
	msg := err.Error()
	switch {
	case errors.Is(err, daemon.ErrNoSession):
		msg = "Not logged in yet"
	case errors.Is(err, context.DeadlineExceeded):
		msg = "Spotify did not answer in time"
	}
	w.statusFor("Error: "+msg, 10*time.Second)
	w.banner.Show(kf6.MessageWarning, msg)
}

// --- Library, Playlists & Cache ---

func (w *Window) loadLibrary() {
	e := w.engine
	if e == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()

		status, err := e.Status(ctx)
		if err != nil {
			mainthread.Start(func() {
				if w.engine == e && !w.quitting {
					w.reportError(err)
				}
			})
			return
		}
		mainthread.Start(func() {
			if w.engine == e && !w.quitting {
				w.username = status.Username
				if !w.restoredSession && (status.Track == nil || status.Stopped) && w.libStore != nil && status.Username != "" {
					if sess, ok := w.libStore.PlaybackSession(status.Username); ok {
						w.restoredSession = true
						w.restoringSession = true
						if status.VolumeSteps > 0 {
							w.np.setVolume(int(status.Volume * 100 / status.VolumeSteps))
						}
						w.applySavedPlaybackPreview(sess)
						w.restoreSavedPlayback(e, sess)
					} else {
						w.restoredSession = true
						w.np.applyStatus(status)
					}
				} else {
					w.restoredSession = true
					w.np.applyStatus(status)
				}
				w.syncTrackViews()
				if w.np.track.URI != "" && !w.np.like.IsEnabled() {
					w.np.refreshLikedState(w.np.track.URI)
				}
				w.loadProfile(status.Username)
			}
		})

		playlists, err := e.Playlists(ctx)
		if err == nil && w.libStore != nil && status.Username != "" {
			_ = w.libStore.SetLastUser(status.Username)
			_ = w.libStore.SavePlaylists(status.Username, playlists)
		}
		mainthread.Start(func() {
			if w.engine != e || w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			selectFirst := len(w.entries) == 0 || w.navIdx < 0
			w.setLibrary(status.Username, playlists, selectFirst)
		})
	}()
}

func (w *Window) reloadPlaylists() {
	e := w.engine
	user := w.username
	if e == nil || user == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		playlists, err := e.Playlists(ctx)
		if err != nil {
			return
		}
		if w.libStore != nil {
			_ = w.libStore.SavePlaylists(user, playlists)
		}
		mainthread.Start(func() {
			if w.engine == e && !w.quitting {
				w.setLibrary(user, playlists, false)
			}
		})
	}()
}

func (w *Window) loadProfile(username string) {
	// Show the cached display name & avatar right away if we have them, or
	// fall back to the username initial until the live profile arrives.
	if w.libStore != nil {
		if cachedName, cachedAvatar, ok := w.libStore.Profile(username); ok {
			if cachedName == "" {
				cachedName = username
			}
			w.top.setProfile(cachedName, cachedAvatar)
		} else {
			w.top.setProfile(username, nil)
		}
	} else {
		w.top.setProfile(username, nil)
	}

	e, web := w.engine, w.web
	if e == nil {
		return
	}
	go func() {
		var name, imageURL string

		// Prefer spclient's internal user-profile-view endpoint, which is not
		// subject to the shared-client 429 rate limits on api.spotify.com/v1/me.
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		spProfile, spErr := e.Profile(ctx)
		cancel()
		if spErr == nil && spProfile != nil {
			name = spProfile.Name
			imageURL = spProfile.ImageURL
		} else if spErr != nil {
			w.log.Debug("spclient profile fetch failed, trying Web API", "error", spErr)
		}

		// Fall back to the Web API if spclient failed or returned no image,
		// retrying once after Retry-After if rate-limited.
		if (spErr != nil || imageURL == "") && web != nil {
			for attempt := range 2 {
				reqCtx, reqCancel := context.WithTimeout(context.Background(), listTimeout)
				profile, err := web.Me(reqCtx)
				reqCancel()
				if err == nil {
					if profile.DisplayName != "" {
						name = profile.DisplayName
					}
					if profile.ImageURL != "" {
						imageURL = profile.ImageURL
					}
					break
				}
				var rl *webapi.RateLimitError
				if attempt == 0 && errors.As(err, &rl) && rl.RetryAfter > 0 && rl.RetryAfter <= 2*time.Minute {
					w.log.Debug("profile Web API rate limited, retrying", "wait", rl.RetryAfter)
					timer := time.NewTimer(rl.RetryAfter + time.Second)
					select {
					case <-e.Done():
						timer.Stop()
						return
					case <-timer.C:
						continue
					}
				}
				if spErr != nil {
					w.log.Warn("loading profile", "error", err)
					return
				}
				break
			}
		}

		if name == "" {
			name = username
		}

		var picture []byte
		if imageURL != "" {
			imgCtx, imgCancel := context.WithTimeout(context.Background(), 20*time.Second)
			var err error
			if picture, err = w.covers.get(imgCtx, imageURL); err != nil {
				w.log.Warn("loading profile picture", "url", imageURL, "error", err)
			}
			imgCancel()
		}

		if w.libStore != nil && username != "" {
			_ = w.libStore.SaveProfile(username, name, imageURL, picture)
		}

		mainthread.Start(func() {
			if w.engine == e && !w.quitting {
				w.top.setProfile(name, picture)
			}
		})
	}()
}

func (w *Window) resetLibrary() {
	w.entries = nil
	w.userPlaylists = nil
	w.navHistory = nil
	w.navIdx = -1
	w.sidebar.Clear()
	w.showTracks("", "", false, nil)
}

func (w *Window) setLibrary(username string, playlists []model.Playlist, openDefault bool) {
	w.userPlaylists = playlists
	w.entries = make([]sidebarEntry, 0, len(playlists)+3)
	w.entries = append(w.entries,
		sidebarEntry{kind: sidebarLiked, name: "Liked Songs", uri: engine.LikedSongsURI(username), length: -1},
		sidebarEntry{kind: sidebarAlbums, name: "Saved Albums"},
		sidebarEntry{kind: sidebarArtists, name: "Followed Artists"},
	)
	for _, p := range playlists {
		w.entries = append(w.entries, sidebarEntry{
			kind:   sidebarPlaylist,
			name:   p.Name,
			uri:    p.URI,
			owner:  p.Owner,
			length: p.Length,
		})
	}

	prevURI := w.contextURI
	prevMode := w.mode
	w.navigating = true
	w.sidebar.SetUpdatesEnabled(false)
	w.sidebar.Clear()
	selectedRow := -1
	for i, entry := range w.entries {
		item := qt.NewQListWidgetItem2(entry.name)
		switch entry.kind {
		case sidebarLiked:
			if ic := uiIcon("emblem-favorite"); ic != nil && !ic.IsNull() {
				item.SetIcon(ic)
			}
			if prevMode == contentTracks && prevURI == entry.uri {
				selectedRow = i
			}
		case sidebarAlbums:
			if ic := uiIcon("media-optical"); ic != nil && !ic.IsNull() {
				item.SetIcon(ic)
			}
			if prevMode == contentSavedAlbums {
				selectedRow = i
			}
		case sidebarArtists:
			if ic := uiIcon("view-media-artist"); ic != nil && !ic.IsNull() {
				item.SetIcon(ic)
			}
			if prevMode == contentFollowedArtists {
				selectedRow = i
			}
		case sidebarPlaylist:
			if ic := uiIcon("view-media-playlist"); ic != nil && !ic.IsNull() {
				item.SetIcon(ic)
			}
			if prevMode == contentTracks && prevURI == entry.uri {
				selectedRow = i
			}
		}
		w.sidebar.AddItemWithItem(item)
	}
	w.sidebar.SetUpdatesEnabled(true)
	if selectedRow >= 0 {
		w.sidebar.SetCurrentRow(selectedRow)
	} else {
		w.sidebar.SetCurrentRow(-1)
	}
	w.navigating = false

	if openDefault {
		w.openHome(true)
	}
}

func (w *Window) setBrowseGrid(grid bool, persist bool) {
	w.browseGrid = grid
	if w.homePage != nil {
		w.homePage.setGridMode(grid)
	}
	if w.searchPage != nil {
		w.searchPage.setGridMode(grid)
	}
	if w.savedAlbumsPage != nil {
		w.savedAlbumsPage.setGridMode(grid)
	}
	if w.followedArtistsPage != nil {
		w.followedArtistsPage.setGridMode(grid)
	}
	if w.artistPage != nil {
		w.artistPage.setGridMode(grid)
	}
	if persist {
		prefs, err := settings.Load(w.configDir)
		if err == nil && prefs.BrowseGridView != grid {
			prefs.BrowseGridView = grid
			if err := settings.Save(w.configDir, prefs); err != nil {
				w.log.Warn("saving browse view mode", "error", err)
			}
		}
	}
}

func (w *Window) applySavedPlaybackPreview(sess model.PlaybackSession) {
	if sess.Track.URI == "" {
		return
	}
	w.np.lastNotifiedURI = sess.Track.URI
	w.np.setTrack(sess.Track)
	w.np.setPosition(sess.PositionMs)
	w.np.setPlaying(false)
	w.np.shuffle.SetChecked(sess.Shuffle)
	w.np.setRepeat(sess.RepeatTrack, sess.RepeatContext)
	if sess.ContextURI != "" {
		w.queue.warmContextCache(sess.ContextURI)
	}
	if sess.Queue != nil && sess.Queue.Current != nil {
		w.queue.show(sess.Queue)
	}
}

func (w *Window) restoreSavedPlayback(e *engine.Engine, sess model.PlaybackSession) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		err := e.RestorePlayback(ctx, sess)
		mainthread.Start(func() {
			if w.engine != e || w.quitting {
				return
			}
			w.restoringSession = false
			if err != nil {
				w.log.Warn("restoring playback session", "error", err)
			}
			w.queue.refresh()
		})
	}()
}

func (w *Window) scheduleSavePlaybackSession() {
	if w.quitting || w.restoringSession || w.np.track.URI == "" {
		return
	}
	if w.saveStateTimer != nil {
		w.saveStateTimer.Start(500)
	}
}

func (w *Window) savePlaybackSession(syncNow bool) {
	if w.libStore == nil || w.username == "" || w.np.track.URI == "" {
		return
	}
	store := w.libStore
	user := w.username
	e := w.engine
	sess := model.PlaybackSession{
		Track:         w.np.track,
		PositionMs:    w.np.currentPosition(),
		Shuffle:       w.np.shuffle.IsChecked(),
		RepeatTrack:   w.np.repeatTrack,
		RepeatContext: w.np.repeatContext,
	}
	cachedQueue := w.queue.last

	persist := func() {
		pq := cachedQueue
		if e != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			live, _, err := e.PlayQueue(ctx)
			cancel()
			if err == nil && live != nil && live.Current != nil {
				pq = live
			}
		}
		if pq != nil {
			sess.ContextURI = pq.ContextURI
			sess.Shuffle = pq.Shuffle
			// Cap persisted upcoming tracks to what the Playing Now panel
			// renders so playback.json stays compact and loads instantly on
			// startup even for huge playlists.
			savedQueue := *pq
			if len(savedQueue.Next) > maxQueueDisplayTracks {
				savedQueue.Next = savedQueue.Next[:maxQueueDisplayTracks]
			}
			sess.Queue = &savedQueue
			if len(pq.Queued) > 0 {
				sess.QueuedURIs = make([]string, 0, len(pq.Queued))
				for _, t := range pq.Queued {
					if t.URI != "" {
						sess.QueuedURIs = append(sess.QueuedURIs, t.URI)
					}
				}
			}
		}
		if err := store.SavePlaybackSession(user, sess); err != nil {
			w.log.Warn("saving playback session", "error", err)
		}
	}

	if syncNow {
		persist()
		return
	}
	go persist()
}

// --- Navigation History ---

func (w *Window) pushNav(target navTarget) {
	if w.navIdx >= 0 && w.navIdx < len(w.navHistory) && w.navHistory[w.navIdx] == target {
		return
	}
	w.navHistory = append(w.navHistory[:w.navIdx+1], target)
	if len(w.navHistory) > 64 {
		w.navHistory = w.navHistory[len(w.navHistory)-64:]
	}
	w.navIdx = len(w.navHistory) - 1
}

func (w *Window) navBack() {
	if w.navIdx <= 0 {
		return
	}
	w.navIdx--
	w.navigateTo(w.navHistory[w.navIdx])
}

func (w *Window) navForward() {
	if w.navIdx < 0 || w.navIdx >= len(w.navHistory)-1 {
		return
	}
	w.navIdx++
	w.navigateTo(w.navHistory[w.navIdx])
}

func (w *Window) navigateTo(t navTarget) {
	w.navigating = true
	defer func() { w.navigating = false }()

	if w.songsAction != nil {
		w.songsAction.SetChecked(true)
	}
	switch t.mode {
	case contentHome:
		w.sidebar.SetCurrentRow(-1)
		w.openHome(false)
	case contentSavedAlbums:
		w.selectSidebarKind(sidebarAlbums, "")
		w.openSavedAlbums(false)
	case contentFollowedArtists:
		w.selectSidebarKind(sidebarArtists, "")
		w.openFollowedArtists(false)
	case contentSearch:
		w.sidebar.SetCurrentRow(-1)
		w.search.SetText(t.query)
		w.executeSearch(t.query, false)
	case contentAlbum:
		w.sidebar.SetCurrentRow(-1)
		w.openAlbum(t.uri, false)
	case contentArtist:
		w.sidebar.SetCurrentRow(-1)
		w.openArtist(t.uri, false)
	case contentTracks:
		row := w.findSidebarURI(t.uri)
		if row >= 0 {
			w.sidebar.SetCurrentRow(row)
			w.openContext(w.entries[row], false)
		} else {
			w.sidebar.SetCurrentRow(-1)
			w.openExternalContext(t.title, t.uri, t.length, false)
		}
	}
}

func (w *Window) selectSidebarKind(kind sidebarKind, uri string) {
	for i, e := range w.entries {
		if e.kind == kind && (uri == "" || e.uri == uri) {
			w.sidebar.SetCurrentRow(i)
			return
		}
	}
}

func (w *Window) findSidebarURI(uri string) int {
	for i, e := range w.entries {
		if e.uri == uri && uri != "" {
			return i
		}
	}
	return -1
}

// --- Opening Views ---

func (w *Window) openSidebarEntry(row int, recordHistory bool) {
	if row < 0 || row >= len(w.entries) {
		return
	}
	entry := w.entries[row]
	switch entry.kind {
	case sidebarAlbums:
		w.openSavedAlbums(recordHistory)
	case sidebarArtists:
		w.openFollowedArtists(recordHistory)
	case sidebarLiked, sidebarPlaylist:
		w.openContext(entry, recordHistory)
	}
}

func (w *Window) openHome(recordHistory bool) {
	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentHome})
	}
	w.navigating = true
	w.sidebar.SetCurrentRow(-1)
	w.navigating = false
	w.mode = contentHome
	w.songsAction.SetChecked(true)
	w.updateListing()
	w.loadHome()
}

func (w *Window) loadHome() {
	e, web := w.engine, w.web
	if e == nil && web == nil {
		return
	}
	w.homePage.setLoading()
	gen := w.viewGen
	store, user := w.libStore, w.username
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel
	go func() {
		defer cancel()
		var recent []model.Track
		if store != nil && user != "" {
			recent = store.RecentTracks(user)
		}

		var (
			data *model.HomeData
			err  error
		)
		if e != nil {
			data, err = e.Home(ctx)
			if err == nil && data != nil {
				data.RecentlyPlayed = recent
			}
		} else if web != nil {
			data, err = web.Home(ctx)
			if err == nil && data != nil && len(data.RecentlyPlayed) == 0 {
				data.RecentlyPlayed = recent
			}
		}
		if ctx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.homePage.setData(data)
		})
	}()
}

func (w *Window) openSavedAlbums(recordHistory bool) {
	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentSavedAlbums})
	}
	w.mode = contentSavedAlbums
	w.songsAction.SetChecked(true)
	w.updateListing()

	e, web := w.engine, w.web
	if e == nil && web == nil {
		return
	}
	w.savedAlbumsPage.setLoading()
	gen := w.viewGen
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel
	go func() {
		defer cancel()
		var (
			albums []model.Album
			err    error
		)
		if e != nil {
			albums, err = e.SavedAlbums(ctx)
		}
		if (e == nil || err != nil) && web != nil {
			albums, err = web.SavedAlbums(ctx)
		}
		if ctx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.savedAlbumsPage.setAlbums(albums)
		})
	}()
}

func (w *Window) openFollowedArtists(recordHistory bool) {
	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentFollowedArtists})
	}
	w.mode = contentFollowedArtists
	w.songsAction.SetChecked(true)
	w.updateListing()

	e, web := w.engine, w.web
	if e == nil && web == nil {
		return
	}
	w.followedArtistsPage.setLoading()
	gen := w.viewGen
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel
	go func() {
		defer cancel()
		var (
			artists []model.Artist
			err     error
		)
		if e != nil {
			artists, err = e.FollowedArtists(ctx)
		}
		if (e == nil || err != nil) && web != nil {
			artists, err = web.FollowedArtists(ctx)
		}
		if ctx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.followedArtistsPage.setArtists(artists)
		})
	}()
}

func (w *Window) openAlbum(albumURI string, recordHistory bool) {
	id := model.SpotifyID(albumURI)
	if id == "" || (w.engine == nil && w.web == nil) {
		return
	}
	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentAlbum, uri: albumURI})
	}
	w.mode = contentAlbum
	w.songsAction.SetChecked(true)
	w.albumPage.setLoading(albumURI)
	w.updateListing()

	gen := w.viewGen
	e, web := w.engine, w.web
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel
	go func() {
		defer cancel()
		var (
			detail *model.AlbumDetail
			saved  bool
			err    error
		)
		if e != nil {
			detail, saved, err = e.AlbumDetail(ctx, albumURI)
		}
		if (e == nil || err != nil) && web != nil {
			detail, err = web.Album(ctx, id)
			if err == nil {
				saved, _ = web.CheckAlbumSaved(ctx, id)
			}
		}
		if ctx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				// Fall back to listing the album tracks directly through spclient.
				w.openExternalContext("Album", albumURI, -1, false)
				return
			}
			w.albumPage.setDetail(detail, saved)
		})
	}()
}

func (w *Window) openArtist(artistURI string, recordHistory bool) {
	id := model.SpotifyID(artistURI)
	if id == "" || (w.engine == nil && w.web == nil) {
		return
	}
	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentArtist, uri: artistURI})
	}
	w.mode = contentArtist
	w.songsAction.SetChecked(true)
	w.artistPage.setLoading(artistURI)
	w.updateListing()

	gen := w.viewGen
	e, web := w.engine, w.web
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel
	go func() {
		defer cancel()
		var (
			detail   *model.ArtistDetail
			followed bool
			err      error
		)
		if e != nil {
			detail, followed, err = e.ArtistDetail(ctx, artistURI)
		}
		if (e == nil || err != nil) && web != nil {
			detail, err = web.Artist(ctx, id)
			if err == nil {
				followed, _ = web.CheckArtistFollowed(ctx, id)
			}
		}
		if ctx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				// Fall back to listing the artist's top tracks directly through spclient.
				w.openExternalContext("Artist", artistURI, -1, false)
				return
			}
			w.artistPage.setDetail(detail, followed)
		})
	}()
}

func (w *Window) openTrackAlbum(track model.Track) {
	if track.AlbumURI != "" {
		w.openAlbum(track.AlbumURI, true)
		return
	}
	id := model.SpotifyID(track.URI)
	if id == "" || (w.engine == nil && w.web == nil) {
		return
	}
	e, web := w.engine, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var (
			full model.Track
			err  error
		)
		if e != nil {
			full, err = e.TrackMeta(ctx, track.URI)
		}
		if (e == nil || err != nil || full.AlbumURI == "") && web != nil {
			full, err = web.Track(ctx, id)
		}
		if err != nil || full.AlbumURI == "" {
			return
		}
		mainthread.Start(func() {
			if !w.quitting {
				w.openAlbum(full.AlbumURI, true)
			}
		})
	}()
}

func (w *Window) openTrackArtist(track model.Track) {
	if len(track.ArtistURIs) > 0 && track.ArtistURIs[0] != "" {
		w.openArtist(track.ArtistURIs[0], true)
		return
	}
	id := model.SpotifyID(track.URI)
	if id == "" || (w.engine == nil && w.web == nil) {
		return
	}
	e, web := w.engine, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var (
			full model.Track
			err  error
		)
		if e != nil {
			full, err = e.TrackMeta(ctx, track.URI)
		}
		if (e == nil || err != nil || len(full.ArtistURIs) == 0) && web != nil {
			full, err = web.Track(ctx, id)
		}
		if err != nil || len(full.ArtistURIs) == 0 || full.ArtistURIs[0] == "" {
			return
		}
		mainthread.Start(func() {
			if !w.quitting {
				w.openArtist(full.ArtistURIs[0], true)
			}
		})
	}()
}

func (w *Window) openExternalContext(name, uri string, length int, recordHistory bool) {
	w.sidebar.SetCurrentRow(-1)
	w.openContext(sidebarEntry{kind: sidebarPlaylist, name: name, uri: uri, length: length}, recordHistory)
}

func (w *Window) openContext(entry sidebarEntry, recordHistory bool) {
	if recordHistory {
		w.pushNav(navTarget{mode: contentTracks, title: entry.name, uri: entry.uri, length: entry.length})
	}
	w.mode = contentTracks
	w.songsAction.SetChecked(true)

	owned := entry.kind == sidebarPlaylist && (entry.owner == "" || entry.owner == w.username)
	var cached []model.Track
	hasCached := false
	if w.libStore != nil && w.username != "" {
		cached, hasCached = w.libStore.Tracks(w.username, entry.uri)
	}

	w.showTracks(entry.name, entry.uri, owned, cached)
	if entry.length == 0 {
		w.showEmpty(entry)
		return
	}

	e := w.engine
	if e == nil {
		if !hasCached {
			w.heading.SetText(entry.name + " — connecting…")
		}
		return
	}
	if !hasCached {
		w.heading.SetText(entry.name + " — loading…")
	}

	gen := w.viewGen
	user := w.username
	pollCtx, cancel := context.WithCancel(context.Background())
	w.viewCancel = cancel

	go func() {
		defer cancel()
		lastResolved, stalled := -1, 0

		for attempt := 0; ; attempt++ {
			reqCtx, reqCancel := context.WithTimeout(pollCtx, listTimeout)
			tracks, complete, err := e.ContextTracks(reqCtx, entry.uri)
			reqCancel()
			if pollCtx.Err() != nil {
				return
			}

			if err == nil && len(tracks) > 0 {
				resolved := countResolvedTracks(tracks)
				if resolved == lastResolved {
					stalled++
				} else {
					lastResolved, stalled = resolved, 0
				}
			}

			done := err != nil || complete || attempt >= tracksPollLimit || stalled >= tracksPollStallLimit
			if done && err == nil && w.libStore != nil && user != "" {
				if complete || len(tracks) > 0 {
					_ = w.libStore.SaveTracks(user, entry.uri, tracks)
				}
			}

			mainthread.Start(func() {
				if w.viewGen != gen || w.engine != e || w.quitting {
					return
				}
				switch {
				case err != nil:
					w.heading.SetText(entry.name)
					w.reportError(err)
				case done:
					w.heading.SetText(entry.name)
					w.setRawTracks(tracks)
					switch {
					case len(tracks) > 0:
					case complete:
						w.showEmpty(entry)
					default:
						w.showMessage(fmt.Sprintf("Couldn't load the songs of “%s”. "+
							"Select it again to retry.", entry.name))
					}
				default:
					if len(tracks) > 0 || !hasCached {
						w.setRawTracks(tracks)
					}
				}
			})
			if done {
				return
			}

			timer := time.NewTimer(tracksPollInterval)
			select {
			case <-pollCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

// --- Multi-Type Search ---

func (w *Window) runSearch() {
	query := strings.TrimSpace(w.search.Text())
	if query == "" {
		return
	}
	w.executeSearch(query, true)
}

func (w *Window) executeSearch(query string, recordHistory bool) {
	if w.engine == nil {
		return
	}

	w.cancelViewPoll()
	if recordHistory {
		w.pushNav(navTarget{mode: contentSearch, query: query})
	}
	w.navigating = true
	w.sidebar.SetCurrentRow(-1)
	w.navigating = false

	w.mode = contentSearch
	w.songsAction.SetChecked(true)
	w.searchPage.setSearching(query)
	w.updateListing()

	gen := w.viewGen
	e, web := w.engine, w.web
	searchCtx, cancel := context.WithTimeout(context.Background(), listTimeout)
	w.viewCancel = cancel

	go func() {
		defer cancel()
		// Use go-librespot's internal Pathfinder search first (not subject to
		// api.spotify.com's 429 rate limits), falling back to Web API if needed.
		results, err := e.Search(searchCtx, query)
		if err != nil && searchCtx.Err() == nil && web != nil {
			w.log.Debug("pathfinder search failed, falling back to Web API", "error", err)
			results, err = web.Search(searchCtx, query)
		}
		if searchCtx.Err() == context.Canceled {
			return
		}
		mainthread.Start(func() {
			if w.viewGen != gen || w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.searchPage.setResults(query, results)
		})
	}()
}

// --- Track Table, Filter & Sort ---

func (w *Window) showTracks(heading, contextURI string, owned bool, tracks []model.Track) {
	w.cancelViewPoll()
	w.contextURI = contextURI
	w.contextOwn = owned
	w.heading.SetText(heading)
	w.sortCol = colNumber
	w.sortDesc = false
	w.tracks.HorizontalHeader().SetSortIndicator(colNumber, qt.AscendingOrder)
	w.filter.SetText("")
	w.rawTracks = tracks
	w.queue.rememberTracks(tracks)
	w.applyFilterAndSort()
	w.tracks.ScrollToTop()
	w.empty = false
	w.updateListing()
}

func (w *Window) setRawTracks(tracks []model.Track) {
	w.rawTracks = tracks
	w.queue.rememberTracks(tracks)
	w.applyFilterAndSort()
}

func (w *Window) toggleSortColumn(col int) {
	if col == w.sortCol {
		w.sortDesc = !w.sortDesc
	} else {
		w.sortCol = col
		w.sortDesc = false
	}
	order := qt.AscendingOrder
	if w.sortDesc {
		order = qt.DescendingOrder
	}
	w.tracks.HorizontalHeader().SetSortIndicator(col, order)
	w.applyFilterAndSort()
}

func (w *Window) applyFilterAndSort() {
	needle := strings.ToLower(strings.TrimSpace(w.filter.Text()))

	type indexedTrack struct {
		origIdx int
		track   model.Track
	}
	filtered := make([]indexedTrack, 0, len(w.rawTracks))
	for i, t := range w.rawTracks {
		if needle != "" {
			if !strings.Contains(strings.ToLower(t.Name), needle) &&
				!strings.Contains(strings.ToLower(t.ArtistNames()), needle) &&
				!strings.Contains(strings.ToLower(t.Album), needle) {
				continue
			}
		}
		filtered = append(filtered, indexedTrack{origIdx: i, track: t})
	}

	if w.sortCol != colNumber || w.sortDesc {
		slices.SortStableFunc(filtered, func(a, b indexedTrack) int {
			var cmp int
			switch w.sortCol {
			case colTitle:
				cmp = strings.Compare(strings.ToLower(a.track.Name), strings.ToLower(b.track.Name))
			case colArtist:
				cmp = strings.Compare(strings.ToLower(a.track.ArtistNames()), strings.ToLower(b.track.ArtistNames()))
			case colAlbum:
				cmp = strings.Compare(strings.ToLower(a.track.Album), strings.ToLower(b.track.Album))
			case colDuration:
				cmp = a.track.DurationMs - b.track.DurationMs
			default:
				cmp = a.origIdx - b.origIdx
			}
			if w.sortDesc {
				return -cmp
			}
			return cmp
		})
	}

	tracks := make([]model.Track, len(filtered))
	origIx := make([]int, len(filtered))
	for i, it := range filtered {
		tracks[i] = it.track
		origIx[i] = it.origIdx
	}
	w.shownOrigIx = origIx
	w.updateTracks(tracks)
}

func (w *Window) showEmpty(entry sidebarEntry) {
	if entry.kind == sidebarLiked {
		w.showMessage("You don't have any liked songs yet.\n\n" +
			"Click the heart on any song to save it here.")
		return
	}
	w.showMessage(fmt.Sprintf("There are no songs to show.\n\n"+
		"The playlist “%s” is empty. Right-click any song to add it here.", entry.name))
}

func (w *Window) showMessage(text string) {
	w.message.SetText(text)
	w.empty = true
	w.updateListing()
}

func (w *Window) updateListing() {
	browseActive := w.songsAction == nil || w.songsAction.IsChecked()
	showTracksHeader := false

	switch {
	case w.lyricsAction != nil && w.lyricsAction.IsChecked():
		w.listing.SetCurrentWidget(w.lyrics.widget)
	case w.coverAction != nil && w.coverAction.IsChecked():
		w.listing.SetCurrentWidget(w.coverView.widget)
	case w.visualizerAction != nil && w.visualizerAction.IsChecked():
		w.listing.SetCurrentWidget(w.visualizer.widget)
	case w.mode == contentHome:
		w.listing.SetCurrentWidget(w.homePage.widget)
	case w.mode == contentSearch:
		w.listing.SetCurrentWidget(w.searchPage.widget)
	case w.mode == contentAlbum:
		w.listing.SetCurrentWidget(w.albumPage.widget)
	case w.mode == contentArtist:
		w.listing.SetCurrentWidget(w.artistPage.widget)
	case w.mode == contentSavedAlbums:
		w.listing.SetCurrentWidget(w.savedAlbumsPage.widget)
	case w.mode == contentFollowedArtists:
		w.listing.SetCurrentWidget(w.followedArtistsPage.widget)
	case w.empty:
		w.listing.SetCurrentWidget(w.message.QWidget)
		showTracksHeader = browseActive
	default:
		w.listing.SetCurrentWidget(w.tracks.QWidget)
		showTracksHeader = browseActive
	}

	w.heading.SetVisible(showTracksHeader)
	w.playView.SetVisible(showTracksHeader && w.contextURI != "" && !w.empty)
	w.filter.SetVisible(showTracksHeader && !w.empty && len(w.rawTracks) > 0)
	if w.top != nil && w.top.home != nil {
		w.top.home.SetChecked(browseActive && w.mode == contentHome)
	}
}

func (w *Window) applyView() {
	w.updateListing()
	if w.lyricsAction.IsChecked() {
		w.lyrics.start(w.np.track)
	} else {
		w.lyrics.stop()
	}
	if w.coverAction.IsChecked() {
		w.coverView.show(w.np.track)
	} else {
		w.coverView.hide()
	}
	if w.visualizerAction.IsChecked() {
		w.visualizer.start(w.np.track)
	} else {
		w.visualizer.stop()
	}
}

func (w *Window) alignBottomBar() {
	origin := qt.NewQPointF3(0, 0)
	defer origin.Delete()
	panel := w.listing.MapTo(w.window.QWidget, origin).X()
	bar := w.np.widget.MapTo(w.window.QWidget, origin).X()
	width := int(panel-bar) - w.np.layout.ContentsMargins().Left() - w.np.layout.Spacing()
	w.np.trackInfo.SetFixedWidth(max(width, 160))
}

// --- Track & Playlist Actions, Context Menus, Devices ---

func (w *Window) setTrackLiked(uri string, liked bool, onDone func(ok bool)) {
	e := w.engine
	if e == nil || uri == "" {
		if onDone != nil {
			onDone(false)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		err := e.SetLiked(ctx, []string{uri}, liked)
		mainthread.Start(func() {
			if w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				if onDone != nil {
					onDone(false)
				}
				return
			}
			if liked {
				w.statusFor("Saved to Liked Songs", 3*time.Second)
			} else {
				w.statusFor("Removed from Liked Songs", 3*time.Second)
			}
			if w.np.track.URI == uri {
				w.np.setLikedUI(liked)
			}
			if w.mode == contentTracks && w.username != "" && w.contextURI == engine.LikedSongsURI(w.username) {
				if row := w.sidebar.CurrentRow(); row >= 0 && row < len(w.entries) && w.entries[row].kind == sidebarLiked {
					w.openContext(w.entries[row], false)
				}
			}
			if onDone != nil {
				onDone(true)
			}
		})
	}()
}

func (w *Window) showTrackContextMenu(track model.Track, contextURI string, removablePos int, globalPos *qt.QPoint) {
	if track.URI == "" {
		return
	}
	menu := qt.NewQMenu(w.window.QWidget)
	menu.SetAttribute(qt.WA_DeleteOnClose)

	menu.AddActionWithText("Play").OnTriggered(func() {
		uri, skip := track.URI, ""
		if contextURI != "" {
			uri, skip = contextURI, track.URI
			w.queue.warmContextCache(contextURI)
		}
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, skip) })
	})

	menu.AddActionWithText("Add to queue").OnTriggered(func() {
		w.command(func(e *engine.Engine, ctx context.Context) error {
			if err := e.AddToQueue(ctx, track.URI); err != nil {
				return err
			}
			mainthread.Start(func() {
				if !w.quitting {
					w.statusFor("Added “"+track.Name+"” to queue", 3*time.Second)
					w.queue.refresh()
				}
			})
			return nil
		})
	})

	menu.AddSeparator()

	menu.AddActionWithText("Save to Liked Songs").OnTriggered(func() {
		w.setTrackLiked(track.URI, true, nil)
	})
	menu.AddActionWithText("Remove from Liked Songs").OnTriggered(func() {
		w.setTrackLiked(track.URI, false, nil)
	})

	if len(w.userPlaylists) > 0 {
		addSub := menu.AddMenuWithTitle("Add to playlist")
		for _, pl := range w.userPlaylists {
			if pl.Owner != "" && w.username != "" && pl.Owner != w.username {
				continue
			}
			plURI, plName := pl.URI, pl.Name
			addSub.AddActionWithText(plName).OnTriggered(func() {
				w.command(func(e *engine.Engine, ctx context.Context) error {
					if err := e.PlaylistAddTracks(ctx, plURI, []string{track.URI}); err != nil {
						return err
					}
					mainthread.Start(func() {
						if !w.quitting {
							w.statusFor("Added “"+track.Name+"” to "+plName, 4*time.Second)
						}
					})
					return nil
				})
			})
		}
	}

	if removablePos >= 0 && contextURI != "" {
		posCopy := removablePos
		menu.AddActionWithText("Remove from this playlist").OnTriggered(func() {
			w.command(func(e *engine.Engine, ctx context.Context) error {
				if err := e.PlaylistRemoveTrack(ctx, contextURI, track.URI, &posCopy); err != nil {
					return err
				}
				mainthread.Start(func() {
					if !w.quitting {
						w.statusFor("Removed “"+track.Name+"” from playlist", 4*time.Second)
						if row := w.findSidebarURI(contextURI); row >= 0 {
							w.openContext(w.entries[row], false)
						}
					}
				})
				return nil
			})
		})
	}

	menu.AddSeparator()

	menu.AddActionWithText("Go to album").OnTriggered(func() { w.openTrackAlbum(track) })
	menu.AddActionWithText("Go to artist").OnTriggered(func() { w.openTrackArtist(track) })

	if webURL := model.SpotifyWebURL(track.URI); webURL != "" {
		menu.AddSeparator()
		menu.AddActionWithText("Copy Spotify link").OnTriggered(func() {
			qt.QGuiApplication_Clipboard().SetText(webURL)
			w.statusFor("Copied Spotify link to clipboard", 3*time.Second)
		})
	}

	menu.Popup(globalPos)
}

func (w *Window) showSidebarContextMenu(pos *qt.QPoint) {
	item := w.sidebar.ItemAt(pos)
	if item == nil {
		return
	}
	row := w.sidebar.Row(item)
	if row < 0 || row >= len(w.entries) {
		return
	}
	entry := w.entries[row]
	if entry.kind != sidebarPlaylist && entry.kind != sidebarLiked {
		return
	}

	menu := qt.NewQMenu(w.window.QWidget)
	menu.SetAttribute(qt.WA_DeleteOnClose)

	menu.AddActionWithText("Play").OnTriggered(func() { w.playSidebarEntry(row) })

	if entry.kind == sidebarPlaylist {
		plID := model.SpotifyID(entry.uri)
		if plID != "" && (w.engine != nil || w.web != nil) {
			if entry.owner == "" || entry.owner == w.username {
				menu.AddActionWithText("Rename playlist…").OnTriggered(func() {
					w.renamePlaylist(entry.uri, plID, entry.name)
				})
			}
			menu.AddSeparator()
			menu.AddActionWithText("Remove / Delete playlist…").OnTriggered(func() {
				w.deletePlaylist(entry.uri, plID, entry.name)
			})
		}
		if webURL := model.SpotifyWebURL(entry.uri); webURL != "" {
			menu.AddSeparator()
			menu.AddActionWithText("Copy Spotify link").OnTriggered(func() {
				qt.QGuiApplication_Clipboard().SetText(webURL)
				w.statusFor("Copied playlist link to clipboard", 3*time.Second)
			})
		}
	}

	menu.Popup(w.sidebar.Viewport().MapToGlobalWithQPoint(pos))
}

func (w *Window) createPlaylist() {
	if w.engine == nil {
		w.statusFor("Log in first to create a playlist", 4*time.Second)
		return
	}
	var ok bool
	name := strings.TrimSpace(qt.QInputDialog_GetText4(w.window.QWidget, "New Playlist", "Playlist name:", qt.QLineEdit__Normal, "", &ok))
	if !ok || name == "" {
		return
	}
	e, web, user := w.engine, w.web, w.username
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		_, err := e.CreatePlaylist(ctx, name)
		if err != nil && web != nil && user != "" {
			_, err = web.CreatePlaylist(ctx, user, name, "", false)
		}
		mainthread.Start(func() {
			if w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.statusFor("Created playlist “"+name+"”", 4*time.Second)
			w.reloadPlaylists()
		})
	}()
}

func (w *Window) renamePlaylist(playlistURI, playlistID, currentName string) {
	if w.engine == nil && w.web == nil {
		return
	}
	var ok bool
	name := strings.TrimSpace(qt.QInputDialog_GetText4(w.window.QWidget, "Rename Playlist", "New name:", qt.QLineEdit__Normal, currentName, &ok))
	if !ok || name == "" || name == currentName {
		return
	}
	e, web := w.engine, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var err error
		if e != nil && playlistURI != "" {
			err = e.RenamePlaylist(ctx, playlistURI, name)
		}
		if (e == nil || err != nil) && web != nil && playlistID != "" {
			err = web.EditPlaylist(ctx, playlistID, name, "")
		}
		mainthread.Start(func() {
			if w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.statusFor("Renamed playlist to “"+name+"”", 4*time.Second)
			w.reloadPlaylists()
		})
	}()
}

func (w *Window) deletePlaylist(playlistURI, playlistID, name string) {
	if w.engine == nil && w.web == nil {
		return
	}
	ans := qt.QMessageBox_Question(w.window.QWidget, "Remove Playlist",
		fmt.Sprintf("Remove “%s” from your library?", name))
	if ans != qt.QMessageBox__Yes {
		return
	}
	e, web := w.engine, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var err error
		if e != nil && playlistURI != "" {
			err = e.RemovePlaylist(ctx, playlistURI)
		}
		if (e == nil || err != nil) && web != nil && playlistID != "" {
			err = web.UnfollowPlaylist(ctx, playlistID)
		}
		mainthread.Start(func() {
			if w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			w.statusFor("Removed playlist “"+name+"”", 4*time.Second)
			w.reloadPlaylists()
		})
	}()
}

func (w *Window) showDevicesMenu() {
	e, web := w.engine, w.web
	if e == nil && web == nil {
		w.statusFor("Log in to see Spotify Connect devices", 4*time.Second)
		return
	}
	pos := qt.QCursor_Pos()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		var (
			devices []model.Device
			err     error
		)
		if e != nil {
			devices, err = e.Devices(ctx)
		}
		if (e == nil || err != nil) && web != nil {
			devices, err = web.Devices(ctx)
		}
		mainthread.Start(func() {
			if w.quitting {
				return
			}
			if err != nil {
				w.reportError(err)
				return
			}
			menu := qt.NewQMenu(w.window.QWidget)
			menu.SetAttribute(qt.WA_DeleteOnClose)
			menu.AddSection("Spotify Connect Devices")
			if len(devices) == 0 {
				a := menu.AddActionWithText("No active devices found")
				a.SetEnabled(false)
			} else {
				for _, d := range devices {
					dev := d
					label := fmt.Sprintf("%s (%s)", dev.Name, dev.Type)
					action := menu.AddActionWithText(label)
					action.SetCheckable(true)
					action.SetChecked(dev.IsActive)
					action.SetEnabled(!dev.IsRestricted)
					action.OnTriggered(func() {
						if dev.IsActive {
							return
						}
						go func() {
							tctx, tcancel := context.WithTimeout(context.Background(), commandTimeout)
							defer tcancel()
							var terr error
							if e != nil {
								terr = e.TransferPlayback(tctx, dev.ID, true)
							}
							if (e == nil || terr != nil) && web != nil {
								terr = web.TransferPlayback(tctx, dev.ID, true)
							}
							mainthread.Start(func() {
								if w.quitting {
									return
								}
								if terr != nil {
									w.reportError(terr)
									return
								}
								w.statusFor("Switched playback to "+dev.Name, 4*time.Second)
							})
						}()
					})
				}
			}
			menu.Popup(pos)
		})
	}()
}

// --- Playback helpers ---

func (w *Window) playContext(uri string) {
	w.queue.warmContextCache(uri)
	shuffle := w.np.shuffle.IsChecked()
	w.command(func(e *engine.Engine, ctx context.Context) error {
		status, err := e.Status(ctx)
		if err != nil {
			return err
		}
		if status.ShuffleContext != shuffle {
			if err := e.SetShuffle(ctx, shuffle); err != nil {
				return err
			}
		}
		return e.Play(ctx, uri, "")
	})
}

func (w *Window) playSidebarEntry(row int) {
	if row < 0 || row >= len(w.entries) {
		return
	}
	entry := w.entries[row]
	if entry.kind != sidebarPlaylist && entry.kind != sidebarLiked {
		return
	}
	if entry.length == 0 || (row == w.sidebar.CurrentRow() && w.empty) {
		w.statusFor(fmt.Sprintf("“%s” has no songs to play", entry.name), 5*time.Second)
		return
	}
	w.playContext(entry.uri)
}

func (w *Window) playPause() {
	if w.np.track.URI != "" {
		w.command((*engine.Engine).PlayPause)
		return
	}
	w.playShown()
}

func (w *Window) playShown() {
	switch {
	case w.empty || (w.contextURI == "" && len(w.shown) == 0):
		w.statusFor("Select a playlist with songs to play it", 5*time.Second)
	case w.contextURI != "":
		w.playContext(w.contextURI)
	default:
		w.playRow(0)
	}
}

func (w *Window) refreshStatus() {
	e := w.engine
	if e == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		status, err := e.Status(ctx)
		if err != nil {
			return
		}
		mainthread.Start(func() {
			if w.engine == e && !w.quitting {
				w.np.applyStatus(status)
				w.syncTrackViews()
			}
		})
	}()
}

func (w *Window) updateTracks(tracks []model.Track) {
	prev := w.shown
	w.shown = tracks

	if len(tracks) == len(prev) {
		changed := false
		for i := range tracks {
			if !sameTrackRow(prev[i], tracks[i]) {
				changed = true
				break
			}
		}
		if !changed {
			return
		}
	}

	w.tracks.SetUpdatesEnabled(false)
	prevBlocked := w.tracks.BlockSignals(true)
	defer func() {
		w.tracks.BlockSignals(prevBlocked)
		w.tracks.SetUpdatesEnabled(true)
	}()

	if len(tracks) != len(prev) {
		w.tracks.SetRowCount(len(tracks))
	}

	for row, t := range tracks {
		if row < len(prev) && sameTrackRow(prev[row], t) {
			continue
		}

		name := t.Name
		if name == "" {
			name = "…"
		}
		duration := ""
		if t.DurationMs > 0 {
			duration = formatDuration(t.DurationMs)
		}
		cells := [5]string{
			colNumber:   strconv.Itoa(row + 1),
			colTitle:    name,
			colArtist:   t.ArtistNames(),
			colAlbum:    t.Album,
			colDuration: duration,
		}

		for col, text := range cells {
			if item := w.tracks.Item(row, col); item != nil {
				item.SetText(text)
				continue
			}
			item := qt.NewQTableWidgetItem2(text)
			if col == colNumber || col == colDuration {
				item.SetTextAlignment2(qt.AlignRight | qt.AlignVCenter)
			}
			w.tracks.SetItem(row, col, item)
		}
	}
}

func (w *Window) playRow(row int) {
	if row < 0 || row >= len(w.shown) {
		return
	}
	uri, skipTo := w.shown[row].URI, ""
	if w.contextURI != "" {
		uri, skipTo = w.contextURI, w.shown[row].URI
		w.queue.warmContextCache(w.contextURI)
	}

	w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, skipTo) })
}

func countResolvedTracks(tracks []model.Track) int {
	n := 0
	for _, t := range tracks {
		if t.Name != "" {
			n++
		}
	}
	return n
}
