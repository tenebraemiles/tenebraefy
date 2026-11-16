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
	tracks  *qt.QTableWidget
	// listing shows either tracks or, when there are none, message.
	listing *qt.QStackedWidget
	message *qt.QLabel
	np      *nowPlaying
	queue   *queuePanel
	login   *qt.QDialog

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
	rightLayout.AddWidget(w.heading.QWidget)
	w.message = qt.NewQLabel2()
	w.message.SetAlignment(qt.AlignCenter)
	w.message.SetWordWrap(true)
	w.message.SetStyleSheet("font-size: 12pt; color: palette(placeholder-text); padding: 24px;")
	w.listing = qt.NewQStackedWidget2()
	w.listing.AddWidget(w.tracks.QWidget)
	w.listing.AddWidget(w.message.QWidget)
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

	file := w.window.MenuBar().AddMenuWithTitle("&File")
	settingsAction := file.AddActionWithText("&Settings…")
	settingsAction.SetShortcut(qt.NewQKeySequence2("Ctrl+,"))
	settingsAction.SetMenuRole(qt.QAction__PreferencesRole)
	settingsAction.OnTriggered(w.showSettings)
	file.AddSeparator()
	exit := file.AddActionWithText("E&xit")
	exit.SetShortcut(qt.NewQKeySequence2("Ctrl+Q"))
	exit.SetMenuRole(qt.QAction__QuitRole)
	exit.OnTriggered(func() { w.window.Close() })

	account := w.window.MenuBar().AddMenuWithTitle("&Account")
	account.AddActionWithText("&Reconnect").OnTriggered(func() { w.restartEngine(false) })
	account.AddActionWithText("&Log out").OnTriggered(func() { w.restartEngine(true) })

	w.queue = newQueuePanel(w)
	w.window.AddDockWidget(qt.RightDockWidgetArea, w.queue.dock)
	toggleQueue := w.queue.dock.ToggleViewAction()
	if icon := qt.QIcon_FromTheme("view-media-playlist"); !icon.IsNull() {
		toggleQueue.SetIcon(icon)
	}
	toggleQueue.SetToolTip("Show or hide the tracks playing next")
	w.np.queue.SetDefaultAction(toggleQueue)
	view := w.window.MenuBar().AddMenuWithTitle("&View")
	view.QWidget.AddAction(toggleQueue)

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
	w.queue.refresh()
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

			w.np.shuffle.SetChecked(status.ShuffleContext)
			if status.ShuffleContext != on && status.Track == nil {
				w.statusFor("Play something first: shuffle applies to what is playing", 5*time.Second)
			}
		})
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

func (w *Window) resetLibrary() {
	w.entries = nil
	w.sidebar.Clear()
	w.showTracks("", "", nil)
}

func (w *Window) setLibrary(username string, playlists []model.Playlist) {
	w.entries = []sidebarEntry{{name: "♥ Liked Songs", uri: engine.LikedSongsURI(username), length: -1}}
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

	w.showTracks(entry.name, entry.uri, nil)
	if entry.length == 0 {
		w.showEmpty(entry.name)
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
						w.showEmpty(entry.name)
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
	w.listing.SetCurrentWidget(w.tracks.QWidget)
}

// showEmpty explains that the playlist called name has no songs.
func (w *Window) showEmpty(name string) {
	w.showMessage(fmt.Sprintf("There are no songs to show.\n\n"+
		"The playlist “%s” is empty. Songs you add to it in Spotify will appear here.", name))
}

// showMessage replaces the track list with text.
func (w *Window) showMessage(text string) {
	w.message.SetText(text)
	w.listing.SetCurrentWidget(w.message.QWidget)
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
