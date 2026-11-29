// Package ui is the Qt Widgets front end.
package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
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
)

const (
	colNumber = iota
	colTitle
	colArtist
	colAlbum
	colDuration
)

// sidebarEntry is a row of the library sidebar.
type sidebarEntry struct {
	name string
	uri  string
	// length is the number of tracks, or -1 when unknown.
	length int
	// liked marks the user's Liked Songs.
	liked bool
}

type Window struct {
	log        *slog.Logger
	newEngine  func() (*engine.Engine, error)
	configDir  string
	covers     *coverCache
	engine     *engine.Engine
	web        *webapi.Client
	loginShown bool

	window  *qt.QMainWindow
	sidebar *qt.QListWidget
	search  *qt.QLineEdit
	heading *qt.QLabel
	// playView plays the playlist on screen from its start.
	playView *qt.QToolButton
	tracks   *qt.QTableWidget
	// listing shows either tracks or, when there are none, message.
	listing *qt.QStackedWidget
	message *qt.QLabel
	// empty is set while the listing shows a message instead of tracks.
	empty bool
	np    *nowPlaying
	queue *queuePanel
	top   *topBar
	tray  *tray
	// The middle panel shows the listing, the album cover or the lyrics,
	// whichever of the view actions is checked.
	lyrics       *lyricsView
	coverView    *coverView
	songsAction  *qt.QAction
	coverAction  *qt.QAction
	lyricsAction *qt.QAction
	login        *qt.QDialog

	entries []sidebarEntry
	// shown is the track list on screen, contextURI the context it belongs to,
	// empty for search results.
	shown      []model.Track
	contextURI string
	// viewGen is bumped whenever the track list changes source, so that
	// results arriving for an older view are discarded.
	viewGen int
}

type Options struct {
	Log *slog.Logger
	// ConfigDir is where the engine stores its state; logging out clears the
	// credentials stored there.
	ConfigDir string
	NewEngine func() (*engine.Engine, error)
}

func NewWindow(opts Options) *Window {
	w := &Window{
		log:       opts.Log,
		newEngine: opts.NewEngine,
		configDir: opts.ConfigDir,
		covers:    newCoverCache(),
	}

	w.window = qt.NewQMainWindow2()
	w.window.SetWindowTitle("tenebraefy")
	w.window.Resize(1400, 760)

	w.sidebar = qt.NewQListWidget2()
	w.sidebar.OnCurrentRowChanged(w.openEntry)
	w.sidebar.OnItemDoubleClicked(func(item *qt.QListWidgetItem) { w.playEntry(w.sidebar.Row(item)) })

	w.search = qt.NewQLineEdit2()
	w.search.SetPlaceholderText("Search tracks…")
	w.search.SetClearButtonEnabled(true)
	w.search.OnReturnPressed(w.runSearch)

	w.heading = qt.NewQLabel2()
	w.heading.SetStyleSheet("font-size: 16pt; font-weight: bold;")

	w.tracks = qt.NewQTableWidget2()
	w.tracks.SetColumnCount(5)
	w.tracks.SetHorizontalHeaderLabels([]string{"#", "Title", "Artist", "Album", "Duration"})
	w.tracks.SetEditTriggers(qt.QAbstractItemView__NoEditTriggers)
	w.tracks.SetSelectionBehavior(qt.QAbstractItemView__SelectRows)
	w.tracks.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	w.tracks.SetAlternatingRowColors(true)
	w.tracks.SetShowGrid(false)
	w.tracks.VerticalHeader().SetVisible(false)
	header := w.tracks.HorizontalHeader()
	header.SetSectionResizeMode(qt.QHeaderView__Interactive)
	header.SetSectionResizeMode2(colTitle, qt.QHeaderView__Stretch)
	header.SetSectionResizeMode2(colNumber, qt.QHeaderView__ResizeToContents)
	header.SetSectionResizeMode2(colDuration, qt.QHeaderView__ResizeToContents)
	header.ResizeSection(colArtist, 220)
	header.ResizeSection(colAlbum, 220)
	w.tracks.OnCellDoubleClicked(func(row, _ int) { w.playRow(row) })

	right := qt.NewQWidget2()
	rightLayout := qt.NewQVBoxLayout2()
	rightLayout.AddWidget(w.search.QWidget)
	w.playView = qt.NewQToolButton2()
	w.playView.SetIcon(qt.QApplication_Style().StandardIcon(qt.QStyle__SP_MediaPlay, nil, nil))
	w.playView.SetIconSize(qt.NewQSize2(24, 24))
	w.playView.SetText("Play")
	w.playView.SetToolTip("Play this playlist from the start, shuffled if shuffle is on")
	w.playView.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	w.playView.OnClicked(w.playShown)
	w.playView.SetVisible(false)
	headingRow := qt.NewQHBoxLayout2()
	headingRow.AddWidget(w.playView.QWidget)
	headingRow.AddWidget2(w.heading.QWidget, 1)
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
	// The view buttons sit under the middle panel's left edge, which moves
	// with the sidebar's width.
	w.sidebar.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		w.alignBottomBar()
	})
	rightLayout.AddWidget(w.listing.QWidget)
	right.SetLayout(rightLayout.QLayout)

	splitter := qt.NewQSplitter3(qt.Horizontal)
	splitter.AddWidget(w.sidebar.QWidget)
	splitter.AddWidget(right)
	splitter.SetStretchFactor(1, 1)
	splitter.SetSizes([]int{240, 860})

	w.np = newNowPlaying(w)

	central := qt.NewQWidget2()
	layout := qt.NewQVBoxLayout2()
	layout.AddWidget2(splitter.QWidget, 1)
	layout.AddWidget(w.np.widget)
	central.SetLayout(layout.QLayout)
	w.window.SetCentralWidget(central)

	// The account button's menu holds the commands, in place of a menu bar.
	w.top = newTopBar()
	w.window.SetMenuWidget(w.top.widget)
	menu := w.top.menu
	// Shortcuts need their actions on a visible widget; the menu is hidden
	// until opened, so every action also goes on the window.
	add := func(action *qt.QAction) *qt.QAction {
		menu.QWidget.AddAction(action)
		w.window.QWidget.AddAction(action)
		return action
	}
	newAction := func(text, shortcut string, triggered func()) *qt.QAction {
		action := qt.NewQAction2(text)
		if shortcut != "" {
			action.SetShortcut(qt.NewQKeySequence2(shortcut))
		}
		if triggered != nil {
			action.OnTriggered(triggered)
		}
		return add(action)
	}

	settingsAction := newAction("&Settings…", "Ctrl+,", w.showSettings)
	settingsAction.SetMenuRole(qt.QAction__PreferencesRole)
	menu.AddSeparator()

	w.queue = newQueuePanel(w)
	w.window.AddDockWidget(qt.RightDockWidgetArea, w.queue.dock)
	toggleQueue := add(w.queue.dock.ToggleViewAction())
	if icon := qt.QIcon_FromTheme("view-media-playlist"); !icon.IsNull() {
		toggleQueue.SetIcon(icon)
	}
	toggleQueue.SetToolTip("Show or hide the tracks playing next")
	w.np.queue.SetDefaultAction(toggleQueue)

	menu.AddSeparator()

	views := qt.NewQActionGroup(w.window.QObject)
	views.SetExclusive(true)
	viewAction := func(text, shortcut, tip, iconName string, button *qt.QToolButton) *qt.QAction {
		action := newAction(text, shortcut, nil)
		action.SetCheckable(true)
		action.SetToolTip(tip)
		if icon := qt.QIcon_FromTheme(iconName); !icon.IsNull() {
			action.SetIcon(icon)
		}
		views.AddAction(action)
		button.SetDefaultAction(action)
		return action
	}
	w.songsAction = viewAction("&Songs", "Ctrl+1", "Show the song list",
		"view-list-details", w.np.songs)
	w.coverAction = viewAction("Album &cover", "Ctrl+2", "Show the album cover of the playing song",
		"media-album-cover", w.np.coverView)
	w.lyricsAction = viewAction("&Lyrics", "Ctrl+3", "Show the lyrics of the playing song",
		"view-media-lyrics", w.np.lyrics)
	w.songsAction.SetChecked(true)
	for _, action := range []*qt.QAction{w.songsAction, w.coverAction, w.lyricsAction} {
		// The action being checked runs the switch; the one unchecked by
		// the group has nothing left to do.
		action.OnToggled(func(checked bool) {
			if checked {
				w.applyView()
			}
		})
	}
	menu.AddSeparator()

	newAction("&Reconnect", "", func() { w.restartEngine(false) })
	newAction("&Log out", "", func() { w.restartEngine(true) })
	menu.AddSeparator()

	exit := newAction("E&xit", "Ctrl+Q", w.quit)
	exit.SetMenuRole(qt.QAction__QuitRole)

	w.tray = newTray(w)
	if prefs, err := settings.Load(w.configDir); err == nil {
		w.tray.setEnabled(prefs.MinimizeToTray)
	}

	w.window.OnCloseEvent(func(super func(*qt.QCloseEvent), event *qt.QCloseEvent) {
		// Detach the engine before stopping it: otherwise its exit is taken
		// for a failure, and the warning shown for it keeps the application
		// running after the window is gone.
		e := w.engine
		w.engine = nil
		w.closeLogin()
		w.window.Hide()
		if e != nil {
			e.Close()
		}
		super(event)
	})

	return w
}

// quit closes the window, stopping the engine, and exits. Closing alone does
// not exit while the window is hidden in the tray.
func (w *Window) quit() {
	w.window.Close()
	qt.QCoreApplication_Quit()
}

func (w *Window) Show() {
	w.window.Show()
	w.startEngine()
}

func (w *Window) status(msg string) {
	w.window.StatusBar().ShowMessage(msg)
}

func (w *Window) statusFor(msg string, d time.Duration) {
	w.window.StatusBar().ShowMessage2(msg, int(d.Milliseconds()))
}

// startEngine creates and starts a playback engine and forwards its events to
// the UI until it stops.
func (w *Window) startEngine() {
	e, err := w.newEngine()
	if err != nil {
		w.status("Failed to start the playback engine")
		qt.QMessageBox_Critical(w.window.QWidget, "tenebraefy", "Failed to start the playback engine:\n\n"+err.Error())
		return
	}

	w.engine = e
	w.web = webapi.New(e.Token)
	w.loginShown = false
	w.status("Connecting to Spotify…")
	e.Start()

	go func() {
		for {
			select {
			case ev := <-e.Events():
				mainthread.Start(func() {
					if w.engine == e {
						w.handleEvent(ev)
					}
				})
			case auth := <-e.AuthCodes():
				mainthread.Start(func() {
					if w.engine == e {
						w.handleAuthCode(auth)
					}
				})
			case <-e.Done():
				mainthread.Start(func() {
					if w.engine == e {
						w.engineStopped(e.Err())
					}
				})
				return
			}
		}
	}()
}

// restartEngine stops the engine and starts a new one, first clearing the
// stored login if logOut is set.
func (w *Window) restartEngine(logOut bool) {
	old := w.engine
	w.engine = nil
	w.closeLogin()
	w.resetLibrary()
	w.np.clear()
	w.np.shuffle.SetChecked(false)
	w.np.setRepeat(false, false)
	w.queue.refresh()
	w.top.setProfile("", nil)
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
			if err != nil {
				qt.QMessageBox_Critical(w.window.QWidget, "tenebraefy", "Failed to log out:\n\n"+err.Error())
			}
			w.startEngine()
		})
	}()
}

func (w *Window) engineStopped(err error) {
	w.engine = nil
	w.closeLogin()
	w.np.clear()
	w.np.shuffle.SetChecked(false)
	w.np.setRepeat(false, false)
	w.queue.refresh()

	msg := "The playback engine stopped."
	if err != nil {
		msg = "The playback engine stopped:\n\n" + err.Error()
	}
	w.status("Disconnected")
	qt.QMessageBox_Warning(w.window.QWidget, "tenebraefy", msg+"\n\nUse Account → Reconnect to try again.")
}

func (w *Window) handleEvent(ev *daemon.ApiEvent) {
	switch ev.Type {
	case daemon.ApiEventTypePlaybackReady:
		w.closeLogin()
		w.status("Connected")
		w.loadLibrary()
		// The quality may have been changed while logging in, when there was
		// no session to take it.
		if prefs, err := settings.Load(w.configDir); err == nil {
			w.applyStreamQuality(prefs.Bitrate)
		}
	case daemon.ApiEventTypePlaybackError:
		data := ev.Data.(daemon.ApiEventDataPlaybackError)
		w.statusFor("Playback error: "+data.Message, 10*time.Second)
	}
	w.np.handleEvent(ev)

	// The cover, lyrics and tray tooltip follow the playing track.
	switch ev.Type {
	case daemon.ApiEventTypeMetadata, daemon.ApiEventTypeStopped:
		w.tray.setTrack(w.np.track)
		if w.lyricsAction.IsChecked() {
			w.lyrics.show(w.np.track)
		}
		if w.coverAction.IsChecked() {
			w.coverView.show(w.np.track)
		}
	}

	// Going inactive resets the player options, shuffle included, without a
	// shuffle event of their own.
	switch ev.Type {
	case daemon.ApiEventTypeInactive, daemon.ApiEventTypeStopped:
		w.refreshStatus()
	}

	// These change what plays next, or in which order.
	switch ev.Type {
	case daemon.ApiEventTypePlaybackReady, daemon.ApiEventTypeMetadata, daemon.ApiEventTypePlaying,
		daemon.ApiEventTypeStopped, daemon.ApiEventTypeShuffleContext:
		w.queue.refresh()
	}
}

// setShuffle turns shuffle on or off, then shows the state the engine ended
// up in: with nothing playing there is no context to shuffle and it stays off.
func (w *Window) setShuffle(on bool) {
	e := w.engine
	if e == nil {
		w.np.shuffle.SetChecked(false)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		err := e.SetShuffle(ctx, on)
		var status *daemon.ApiStatus
		if err == nil {
			status, err = e.Status(ctx)
		}

		mainthread.Start(func() {
			if w.engine != e {
				return
			}
			if err != nil {
				w.np.shuffle.SetChecked(!on)
				w.reportError(err)
				return
			}

			// The engine may refuse: some contexts do not allow shuffling.
			w.np.shuffle.SetChecked(status.ShuffleContext)
		})
	}()
}

// setRepeat sets the repeat mode the repeat button already shows. Should the
// engine refuse, the button is set back to the engine's state.
func (w *Window) setRepeat(mode engine.RepeatMode) {
	e := w.engine
	if e == nil {
		w.np.setRepeat(false, false)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		if err := e.SetRepeat(ctx, mode); err != nil {
			mainthread.Start(func() {
				if w.engine != e {
					return
				}
				w.reportError(err)
				if errors.Is(err, daemon.ErrNoSession) {
					// Not logged in: there is no state to fall back to.
					w.np.setRepeat(false, false)
				} else {
					w.refreshStatus()
				}
			})
		}
	}()
}

// handleAuthCode shows the device authorization code, or hides it when auth
// is nil because the code was used or expired.
func (w *Window) handleAuthCode(auth *daemon.ApiDeviceAuth) {
	if auth == nil {
		w.closeLogin()
		return
	}

	w.closeLogin()
	w.status("Waiting for you to log in…")

	text := fmt.Sprintf(
		`<p>To log in, open <a href="%[1]s">%[1]s</a> and approve tenebraefy.</p>`+
			`<p>If asked for a code, enter:</p><p style="font-size: 20pt; font-weight: bold;">%[2]s</p>`,
		auth.Url, auth.Code)

	label := qt.NewQLabel3(text)
	label.SetWordWrap(true)
	label.SetOpenExternalLinks(true)
	label.SetTextInteractionFlags(qt.TextBrowserInteraction)

	open := qt.NewQPushButton3("Open browser")
	open.OnClicked(func() { qt.QDesktopServices_OpenUrl(qt.NewQUrl3(auth.Url)) })

	layout := qt.NewQVBoxLayout2()
	layout.AddWidget(label.QWidget)
	layout.AddWidget(open.QWidget)

	w.login = qt.NewQDialog(w.window.QWidget)
	w.login.SetWindowTitle("Log in to Spotify")
	w.login.SetLayout(layout.QLayout)
	w.login.SetMinimumWidth(460)
	w.login.Show()

	// Open the browser once per engine; a refreshed code only updates the
	// dialog.
	if !w.loginShown {
		w.loginShown = true
		qt.QDesktopServices_OpenUrl(qt.NewQUrl3(auth.Url))
	}
}

func (w *Window) closeLogin() {
	if w.login != nil {
		w.login.Close()
		w.login.DeleteLater()
		w.login = nil
	}
}

// command runs an engine call in the background and reports failures in the
// status bar.
func (w *Window) command(fn func(*engine.Engine, context.Context) error) {
	e := w.engine
	if e == nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		if err := fn(e, ctx); err != nil {
			mainthread.Start(func() { w.reportError(err) })
		}
	}()
}

func (w *Window) reportError(err error) {
	w.log.Warn("request failed", "error", err)
	msg := err.Error()
	switch {
	case errors.Is(err, daemon.ErrNoSession):
		msg = "not logged in yet"
	case errors.Is(err, context.DeadlineExceeded):
		msg = "Spotify did not answer in time"
	}
	w.statusFor("Error: "+msg, 10*time.Second)
}

// loadLibrary fills the sidebar with Liked Songs and the user's playlists and
// syncs the now-playing bar with the player.
func (w *Window) loadLibrary() {
	e := w.engine
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()

		status, err := e.Status(ctx)
		if err != nil {
			mainthread.Start(func() { w.reportError(err) })
			return
		}
		mainthread.Start(func() {
			if w.engine == e {
				w.np.applyStatus(status)
				w.loadProfile(status.Username)
			}
		})

		playlists, err := e.Playlists(ctx)
		mainthread.Start(func() {
			if w.engine != e {
				return
			}
			if err != nil {
				w.reportError(err)
			}
			w.setLibrary(status.Username, playlists)
		})
	}()
}

// loadProfile shows the user's name and picture in the account button,
// starting with the initial of username until the profile arrives.
func (w *Window) loadProfile(username string) {
	w.top.setProfile(username, nil)

	e, web := w.engine, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()

		profile, err := web.Me(ctx)
		if err != nil {
			w.log.Warn("loading profile", "error", err)
			return
		}
		name := profile.DisplayName
		if name == "" {
			name = username
		}

		var picture []byte
		if profile.ImageURL != "" {
			if picture, err = w.covers.get(ctx, profile.ImageURL); err != nil {
				w.log.Warn("loading profile picture", "error", err)
			}
		}

		mainthread.Start(func() {
			if w.engine == e {
				w.top.setProfile(name, picture)
			}
		})
	}()
}

func (w *Window) resetLibrary() {
	w.entries = nil
	w.sidebar.Clear()
	w.showTracks("", "", nil)
}

func (w *Window) setLibrary(username string, playlists []model.Playlist) {
	w.entries = []sidebarEntry{{name: "♥ Liked Songs", uri: engine.LikedSongsURI(username), length: -1, liked: true}}
	for _, p := range playlists {
		w.entries = append(w.entries, sidebarEntry{name: p.Name, uri: p.URI, length: p.Length})
	}

	w.sidebar.Clear()
	for _, entry := range w.entries {
		w.sidebar.AddItem(entry.name)
	}
	w.sidebar.SetCurrentRow(0)
}

// openEntry shows the tracks of the sidebar entry at row.
func (w *Window) openEntry(row int) {
	if row < 0 || row >= len(w.entries) || w.engine == nil {
		return
	}
	entry := w.entries[row]

	// Choosing a playlist asks for its songs, so the other views make way.
	w.songsAction.SetChecked(true)
	w.showTracks(entry.name, entry.uri, nil)
	if entry.length == 0 {
		w.showEmpty(entry)
		return
	}
	w.heading.SetText(entry.name + " — loading…")
	gen := w.viewGen
	e := w.engine

	go func() {
		for attempt := 0; ; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
			tracks, complete, err := e.ContextTracks(ctx, entry.uri)
			cancel()

			done := err != nil || complete || attempt >= tracksPollLimit
			stale := mainthread.Wait2(func() bool {
				if w.viewGen != gen {
					return true
				}
				switch {
				case err != nil:
					w.heading.SetText(entry.name)
					w.reportError(err)
				case done:
					w.heading.SetText(entry.name)
					w.updateTracks(tracks)
					switch {
					case len(tracks) > 0:
					case complete:
						w.showEmpty(entry)
					default:
						w.showMessage(fmt.Sprintf("Couldn't load the songs of “%s”. "+
							"Select it again to retry.", entry.name))
					}
				default:
					w.updateTracks(tracks)
				}
				return false
			})
			if stale || done {
				return
			}

			time.Sleep(tracksPollInterval)
		}
	}()
}

func (w *Window) runSearch() {
	query := w.search.Text()
	if query == "" || w.engine == nil {
		return
	}

	w.sidebar.ClearSelection()
	w.songsAction.SetChecked(true)
	w.showTracks(fmt.Sprintf("Results for “%s” — searching…", query), "", nil)
	gen := w.viewGen
	web := w.web

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()

		tracks, err := web.SearchTracks(ctx, query)
		mainthread.Start(func() {
			if w.viewGen != gen {
				return
			}
			w.heading.SetText(fmt.Sprintf("Results for “%s”", query))
			if err != nil {
				w.reportError(err)
				return
			}
			w.updateTracks(tracks)
			if len(tracks) == 0 {
				w.showMessage(fmt.Sprintf("No songs match “%s”.", query))
			}
		})
	}()
}

// showTracks switches the track list to a new source.
func (w *Window) showTracks(heading, contextURI string, tracks []model.Track) {
	w.viewGen++
	w.contextURI = contextURI
	w.heading.SetText(heading)
	w.updateTracks(tracks)
	w.tracks.ScrollToTop()
	w.empty = false
	w.updateListing()
}

// showEmpty explains that entry has no songs.
func (w *Window) showEmpty(entry sidebarEntry) {
	if entry.liked {
		w.showMessage("You don't have any liked songs yet.\n\n" +
			"Songs you like in Spotify will appear here.")
		return
	}
	w.showMessage(fmt.Sprintf("There are no songs to show.\n\n"+
		"The playlist “%s” is empty. Songs you add to it in Spotify will appear here.", entry.name))
}

// showMessage replaces the track list with text.
func (w *Window) showMessage(text string) {
	w.message.SetText(text)
	w.empty = true
	w.updateListing()
}

// updateListing shows the view chosen with the view buttons: the lyrics, the
// album cover, or the tracks or the message explaining their absence. The
// heading and its play button describe the playlist, so they show only with
// the song list.
func (w *Window) updateListing() {
	songs := w.songsAction == nil || w.songsAction.IsChecked()
	switch {
	case w.lyricsAction != nil && w.lyricsAction.IsChecked():
		w.listing.SetCurrentWidget(w.lyrics.widget)
	case w.coverAction != nil && w.coverAction.IsChecked():
		w.listing.SetCurrentWidget(w.coverView.widget)
	case w.empty:
		w.listing.SetCurrentWidget(w.message.QWidget)
	default:
		w.listing.SetCurrentWidget(w.tracks.QWidget)
	}
	w.heading.SetVisible(songs)
	w.playView.SetVisible(songs && w.contextURI != "" && !w.empty)
}

// applyView switches the middle panel to the checked view action.
func (w *Window) applyView() {
	if w.lyricsAction.IsChecked() {
		w.lyrics.start(w.np.track)
	} else {
		w.lyrics.stop()
	}
	if w.coverAction.IsChecked() {
		w.coverView.show(w.np.track)
	}
	w.updateListing()
}

// alignBottomBar sizes the track info at the bottom left so that the view
// buttons after it start under the middle panel's left edge.
func (w *Window) alignBottomBar() {
	origin := qt.NewQPointF3(0, 0)
	panel := w.listing.MapTo(w.window.QWidget, origin).X()
	bar := w.np.widget.MapTo(w.window.QWidget, origin).X()
	width := int(panel-bar) - w.np.layout.ContentsMargins().Left() - w.np.layout.Spacing()
	w.np.trackInfo.SetFixedWidth(max(width, 120))
}

// playEntry plays the sidebar entry at row from its start, shuffled when the
// shuffle button is on.
func (w *Window) playEntry(row int) {
	if row < 0 || row >= len(w.entries) {
		return
	}
	entry := w.entries[row]
	// The first click of the double click has opened the entry, so an empty
	// one is already known as such if its listing has finished.
	if entry.length == 0 || (row == w.sidebar.CurrentRow() && w.empty) {
		w.statusFor(fmt.Sprintf("“%s” has no songs to play", entry.name), 5*time.Second)
		return
	}

	// The engine applies its own shuffle setting when it loads, and that
	// setting can drift from the button, for one when another device takes
	// over. Correct it first, but only when it differs: with a context loaded,
	// changing it reshuffles that context, which may first fetch all of it.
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
		return e.Play(ctx, entry.uri, "")
	})
}

// playPause pauses or resumes what is loaded, or with nothing loaded plays
// what is on screen.
func (w *Window) playPause() {
	if w.np.track.URI != "" {
		w.command((*engine.Engine).PlayPause)
		return
	}
	w.playShown()
}

// playShown plays the playlist on screen from its start, or the first search
// result. With shuffle on the engine starts the playlist on a random track.
func (w *Window) playShown() {
	switch {
	case w.empty || (w.contextURI == "" && len(w.shown) == 0):
		w.statusFor("Select a playlist with songs to play it", 5*time.Second)
	case w.contextURI != "":
		uri := w.contextURI
		w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, "") })
	default:
		w.playRow(0)
	}
}

// refreshStatus syncs the now-playing bar with the player.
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
			if w.engine == e {
				w.np.applyStatus(status)
			}
		})
	}()
}

// updateTracks refreshes the rows of the current track list.
func (w *Window) updateTracks(tracks []model.Track) {
	w.shown = tracks
	w.tracks.SetRowCount(len(tracks))

	for row, t := range tracks {
		name := t.Name
		if name == "" {
			name = "…"
		}
		cells := []string{
			colNumber:   fmt.Sprint(row + 1),
			colTitle:    name,
			colArtist:   t.ArtistNames(),
			colAlbum:    t.Album,
			colDuration: formatDuration(t.DurationMs),
		}
		if t.DurationMs == 0 {
			cells[colDuration] = ""
		}

		for col, text := range cells {
			if item := w.tracks.Item(row, col); item != nil {
				if item.Text() != text {
					item.SetText(text)
				}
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
	}

	w.command(func(e *engine.Engine, ctx context.Context) error { return e.Play(ctx, uri, skipTo) })
}
