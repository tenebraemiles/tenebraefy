package ui

import (
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// tray is the system tray icon. It is shown while minimizing to the tray is
// on, and brings back the window that minimizing hid.
type tray struct {
	w    *Window
	icon *qt.QSystemTrayIcon
	// enabled is set while minimizing hides the window to the tray.
	enabled bool
}

func newTray(w *Window) *tray {
	t := &tray{w: w}

	t.icon = qt.NewQSystemTrayIcon4(AppIcon(), w.window.QObject)
	t.icon.SetToolTip("tenebraefy")
	t.icon.OnActivated(func(reason qt.QSystemTrayIcon__ActivationReason) {
		if reason == qt.QSystemTrayIcon__Trigger || reason == qt.QSystemTrayIcon__DoubleClick {
			t.toggleWindow()
		}
	})

	menu := qt.NewQMenu2()
	menu.AddActionWithText("&Show tenebraefy").OnTriggered(t.restore)
	menu.AddSeparator()
	menu.AddActionWithText("&Play/Pause").OnTriggered(w.playPause)
	menu.AddActionWithText("&Next").OnTriggered(func() { w.command((*engine.Engine).Next) })
	menu.AddActionWithText("P&revious").OnTriggered(func() { w.command((*engine.Engine).Prev) })
	menu.AddSeparator()
	menu.AddActionWithText("&Quit").OnTriggered(w.quit)
	t.icon.SetContextMenu(menu)

	// Minimizing hides the window while the tray icon is there to bring it
	// back. The hide is posted rather than done in the event handler, as
	// hiding a window while its state is still changing confuses some
	// window managers.
	w.window.OnChangeEvent(func(super func(*qt.QEvent), event *qt.QEvent) {
		super(event)
		if t.enabled && event.Type() == qt.QEvent__WindowStateChange && w.window.IsMinimized() {
			mainthread.Start(func() {
				if t.enabled && w.window.IsMinimized() {
					w.window.Hide()
				}
			})
		}
	})

	return t
}

// available reports whether the desktop has a system tray to show the icon
// in.
func (t *tray) available() bool {
	return qt.QSystemTrayIcon_IsSystemTrayAvailable()
}

// setEnabled turns minimizing to the tray on or off. Turning it off while the
// window is hidden in the tray brings the window back, as nothing else could.
func (t *tray) setEnabled(on bool) {
	t.enabled = on && t.available()
	t.icon.SetVisible(t.enabled)
	if !t.enabled && !t.w.window.IsVisible() {
		t.restore()
	}
}

// restore shows the window again, in front of the others.
func (t *tray) restore() {
	t.w.window.ShowNormal()
	t.w.window.Raise()
	t.w.window.ActivateWindow()
}

// toggleWindow hides the window to the tray if it is showing, and shows it
// otherwise.
func (t *tray) toggleWindow() {
	if t.w.window.IsVisible() && !t.w.window.IsMinimized() {
		t.w.window.Hide()
		return
	}
	t.restore()
}

// setTrack names the playing track in the icon's tooltip.
func (t *tray) setTrack(track model.Track) {
	if track.URI == "" {
		t.icon.SetToolTip("tenebraefy")
		return
	}
	t.icon.SetToolTip(track.Name + " · " + track.ArtistNames())
}
