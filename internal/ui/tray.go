package ui

import (
	"runtime"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/kf6"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// tray integrates with KDE Plasma's native StatusNotifierItem (KStatusNotifierItem)
// D-Bus protocol, working seamlessly on both Wayland and X11. Left-click
// toggles the window, middle-click toggles play/pause, and scrolling adjusts
// volume.
type tray struct {
	w            *Window
	menu         *qt.QMenu
	toggleAction *qt.QAction
	playAction   *qt.QAction
	sni          *kf6.StatusNotifierItem

	// enabled is set while minimizing or closing hides the window to the tray.
	enabled bool
	// told is set once the user has been told that hiding the window keeps
	// tenebraefy running.
	told bool
}

func newTray(w *Window) *tray {
	t := &tray{w: w}

	t.menu = qt.NewQMenu(w.window.QWidget)
	t.toggleAction = t.menu.AddActionWithText("&Hide Tenebraefy")
	t.toggleAction.OnTriggered(t.toggleWindow)
	t.menu.OnAboutToShow(t.prepareMenu)
	t.menu.OnShowEvent(func(super func(*qt.QShowEvent), event *qt.QShowEvent) {
		super(event)
		kf6.SyncPopupCorners(t.menu.QWidget)
	})
	t.menu.AddSeparator()
	t.playAction = t.menu.AddActionWithText("&Play/Pause")
	t.playAction.OnTriggered(w.playPause)
	t.menu.AddActionWithText("&Next").OnTriggered(func() { w.command((*engine.Engine).Next) })
	t.menu.AddActionWithText("P&revious").OnTriggered(func() { w.command((*engine.Engine).Prev) })
	t.menu.AddSeparator()
	t.menu.AddActionWithText("&Quit").OnTriggered(w.quit)
	kf6.StylePopupMenu(t.menu)

	return t
}

func (t *tray) prepareMenu() {
	t.syncToggleAction()
	kf6.StylePopupMenu(t.menu)
}

func (t *tray) refreshTheme() {
	if t != nil && t.menu != nil {
		kf6.StylePopupMenu(t.menu)
	}
}

func (t *tray) syncToggleAction() {
	if t == nil {
		return
	}
	if t.toggleAction != nil {
		if t.w.window.IsVisible() && !t.w.window.IsMinimized() {
			t.toggleAction.SetText("&Hide Tenebraefy")
		} else {
			t.toggleAction.SetText("&Show Tenebraefy")
		}
	}
	if t.playAction != nil && t.w.np != nil {
		if t.w.np.playing {
			t.playAction.SetText("&Pause")
		} else {
			t.playAction.SetText("&Play")
		}
	}
}

// handleWindowStateChange hides the window to the tray when minimized.
// The hide is posted rather than done synchronously in the event handler, as
// hiding a window while its state is still changing confuses some window
// managers.
func (t *tray) handleWindowStateChange() {
	if t.enabled && t.w.window.IsMinimized() {
		mainthread.Start(func() {
			if t.enabled && !t.w.quitting && t.w.window.IsMinimized() {
				t.hideWindow()
			}
		})
	}
}

// available reports whether a system tray / StatusNotifierHost is available.
func (t *tray) available() bool {
	return true
}

// setEnabled turns minimizing/closing to the KDE system tray on or off.
func (t *tray) setEnabled(on bool) {
	wasEnabled := t.enabled
	t.enabled = on
	if t.enabled {
		if t.sni == nil {
			t.sni = kf6.NewStatusNotifierItem("tenebraefy", t.w.window.QObject, AppIcon(), t.menu, kf6.SNICallbacks{
				OnActivate:          t.toggleWindow,
				OnSecondaryActivate: t.w.playPause,
				OnScroll: func(delta int, _ bool) {
					if delta > 0 {
						t.w.np.adjustVolume(5)
					} else if delta < 0 {
						t.w.np.adjustVolume(-5)
					}
				},
			})
			t.setTrack(t.w.np.track)
		} else {
			t.sni.SetStatus(kf6.SNIActive)
		}
	} else {
		if t.sni != nil {
			t.sni.Close()
			t.sni = nil
		}
		if wasEnabled && !t.w.window.IsVisible() {
			t.restore()
		}
	}
}

// hide removes the tray icon during application shutdown.
func (t *tray) hide() {
	t.enabled = false
	if t.sni != nil {
		t.sni.Close()
		t.sni = nil
	}
}

// hideWindow hides the window to the tray, sending a KDE Plasma notification
// the first time so the user knows playback continues.
func (t *tray) hideWindow() {
	t.w.window.Hide()
	if t.w.visualizer != nil {
		t.w.visualizer.setWindowVisible(false)
	}
	if t.w.queue != nil {
		t.w.queue.setWindowVisible(false)
	}
	t.syncToggleAction()
	if !t.told {
		t.told = true
		body := "Music keeps playing in the system tray. Click the tray icon to show the window, middle-click to play/pause, or scroll to adjust volume."
		if runtime.GOOS == "windows" {
			body = "Music keeps playing in the system tray. Click the tray icon to show the window, middle-click to play/pause, or right-click for playback controls."
		}
		kf6.Notify(
			"notification",
			"Tenebraefy is still running",
			body,
			"tenebraefy",
			nil,
		)
	}
}

// restore shows the window again, in front of the others, preserving
// maximized state if it was maximized before hiding.
func (t *tray) restore() {
	if t.w.window.IsMinimized() {
		t.w.window.SetWindowState(t.w.window.WindowState() &^ qt.WindowMinimized)
	}
	t.w.window.Show()
	t.w.window.Raise()
	t.w.window.ActivateWindow()
	if t.w.visualizer != nil {
		t.w.visualizer.setWindowVisible(true)
	}
	if t.w.queue != nil {
		t.w.queue.setWindowVisible(true)
	}
	t.syncToggleAction()
}

// toggleWindow hides the window to the tray if it is showing, and shows it
// otherwise.
func (t *tray) toggleWindow() {
	if t.w.window.IsVisible() && !t.w.window.IsMinimized() {
		t.hideWindow()
		return
	}
	t.restore()
}

// setTrack updates the KDE StatusNotifierItem tooltip with the playing track.
func (t *tray) setTrack(track model.Track) {
	if t.sni == nil {
		return
	}
	if track.URI == "" {
		t.sni.SetToolTip(AppIcon(), "Tenebraefy", "Nothing playing")
		return
	}
	sub := track.ArtistNames()
	if track.Album != "" {
		if sub != "" {
			sub += " — " + track.Album
		} else {
			sub = track.Album
		}
	}
	t.sni.SetToolTip(AppIcon(), track.Name, sub)
}
