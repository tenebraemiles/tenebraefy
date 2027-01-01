//go:build !linux || nokf6

// Package kf6 provides native desktop integration on top of Qt 6. On Windows
// 11 (and other non-Linux platforms), it uses pure Qt 6 APIs (QSystemTrayIcon,
// native Windows 11 / Fusion styles & palettes, dismissible banners, and
// authenticated local single-instance IPC) without requiring KDE Frameworks.
package kf6

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

type appMetadata struct {
	component   string
	displayName string
	version     string
	summary     string
	homepage    string
	orgDomain   string
}

var (
	metaMu  sync.RWMutex
	appMeta appMetadata

	colorSchemeCb      func(string)
	colorSchemeActions map[string]*qt.QAction
	activeColorScheme  string
	appliedDark        bool
	themeApplied       bool
	applyingTheme      bool

	trayMu     sync.Mutex
	activeTray *qt.QSystemTrayIcon
)

// InitTheme is a no-op outside Linux; Qt 6 uses the platform theme directly.
func InitTheme() {}

// InitStyle initializes the Fusion widget style with a complete Windows 11
// Dark or Light palette matching the current OS theme. Using Fusion for all
// three modes (System Default, Dark, Light) avoids Qt's QWindows11Style
// palette/stylesheet bugs and guarantees consistent theme switching.
func InitStyle() {
	activeColorScheme = "system"
	applyResolvedTheme(platformPrefersDark())
}

// InitApp stores application metadata for the About dialog and configures Qt's
// application identity.
func InitApp(component, displayName, version, summary, homepage, orgDomain string) {
	metaMu.Lock()
	appMeta = appMetadata{
		component:   component,
		displayName: displayName,
		version:     version,
		summary:     summary,
		homepage:    homepage,
		orgDomain:   orgDomain,
	}
	metaMu.Unlock()

	qt.QCoreApplication_SetApplicationVersion(version)
	qt.QCoreApplication_SetOrganizationDomain(orgDomain)
}

// DBusService enforces a single running instance via an authenticated loopback
// lockfile so launching Tenebraefy again focuses the existing window.
type DBusService struct {
	srv *localInstanceServer
}

func NewDBusService(onActivate func()) *DBusService {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return &DBusService{}
	}
	lockPath := filepath.Join(cacheDir, "tenebraefy", "instance.lock")
	srv, activated, err := startOrActivateInstance(lockPath, func() {
		if onActivate != nil {
			mainthread.Start(onActivate)
		}
	})
	if err == nil && activated {
		os.Exit(0)
	}
	return &DBusService{srv: srv}
}

func (d *DBusService) Close() {
	if d != nil && d.srv != nil {
		d.srv.Close()
		d.srv = nil
	}
}

// SetColorSchemeCallback registers a callback invoked whenever the user picks
// a color scheme ("system", "dark", or "light") from the Color Scheme menu.
func SetColorSchemeCallback(cb func(string)) {
	colorSchemeCb = cb
}

// ApplyColorScheme applies a persisted color scheme ("system", "dark", or
// "light") and syncs the Color Scheme menu checkmarks without re-firing the
// persistence callback.
func ApplyColorScheme(scheme string) {
	switch scheme {
	case "dark":
		activeColorScheme = "dark"
		applyResolvedTheme(true)
	case "light":
		activeColorScheme = "light"
		applyResolvedTheme(false)
	default:
		activeColorScheme = "system"
		applyResolvedTheme(platformPrefersDark())
	}
	if act, ok := colorSchemeActions[activeColorScheme]; ok && act != nil {
		act.SetChecked(true)
	}
}

// SyncSystemColorScheme re-reads the OS Dark/Light preference when the active
// color scheme is "system" (for example when Windows toggles Dark/Light mode
// while Tenebraefy is running).
func SyncSystemColorScheme() {
	if applyingTheme || activeColorScheme != "system" {
		return
	}
	wantDark := platformPrefersDark()
	if !themeApplied || wantDark != appliedDark {
		applyResolvedTheme(wantDark)
	}
}

func isDecoratedWindow(w *qt.QWidget) bool {
	if w == nil || !w.IsWindow() || !w.IsVisible() {
		return false
	}
	wt := w.WindowType()
	return wt == qt.Window || wt == qt.Dialog
}

// SyncWindowTitleBar updates a top-level window's native Windows title bar to
// match the currently applied Dark or Light theme. Call right after Show().
func SyncWindowTitleBar(w *qt.QWidget) {
	if !isDecoratedWindow(w) {
		return
	}
	applyPlatformTitleBar(w.WinId(), appliedDark)
}

// StylePopupMenu applies a clean, modern Windows 11-style stylesheet to a
// popup QMenu (such as the system tray context menu) matching the active Dark
// or Light theme.
func StylePopupMenu(menu *qt.QMenu) {
	if menu == nil {
		return
	}
	var bg, fg, border, hoverBg, hoverFg, sep, disabledFg string
	if appliedDark {
		bg = "#25262c"
		fg = "#f0f2f5"
		border = "#3e404a"
		hoverBg = "#373944"
		hoverFg = "#ffffff"
		sep = "#3a3c46"
		disabledFg = "#767b86"
	} else {
		bg = "#ffffff"
		fg = "#18181b"
		border = "#d4d7de"
		hoverBg = "#eaecef"
		hoverFg = "#18181b"
		sep = "#e2e5eb"
		disabledFg = "#969ba5"
	}
	qss := fmt.Sprintf(
		"QMenu { background-color: %s; color: %s; border: 1px solid %s; padding: 4px 0px; } "+
			"QMenu::item { background-color: transparent; color: %s; padding: 6px 24px 6px 14px; margin: 1px 5px; border-radius: 4px; } "+
			"QMenu::item:selected { background-color: %s; color: %s; } "+
			"QMenu::item:disabled { color: %s; } "+
			"QMenu::separator { height: 1px; background-color: %s; margin: 4px 10px; }",
		bg, fg, border, fg, hoverBg, hoverFg, disabledFg, sep,
	)
	if menu.StyleSheet() != qss {
		menu.SetStyleSheet(qss)
	}
}

// SyncPopupCorners applies Windows 11 native rounded popup corners to a shown
// popup widget (e.g., inside QMenu::showEvent).
func SyncPopupCorners(w *qt.QWidget) {
	if w == nil || !w.IsVisible() {
		return
	}
	applyPlatformPopupCorners(w.WinId())
}

// AddColorSchemeMenu inserts a Color Scheme submenu (System Default, Dark,
// Light) into menu.
func AddColorSchemeMenu(menu *qt.QMenu, parent *qt.QObject) {
	if menu == nil {
		return
	}
	sub := menu.AddMenuWithTitle("Color Scheme")
	group := qt.NewQActionGroup(parent)
	group.SetExclusive(true)
	colorSchemeActions = make(map[string]*qt.QAction, 3)

	if activeColorScheme == "" {
		activeColorScheme = "system"
	}

	addChoice := func(id, label string, apply func()) {
		act := sub.AddActionWithText(label)
		act.SetCheckable(true)
		act.SetChecked(activeColorScheme == id)
		group.AddAction(act)
		colorSchemeActions[id] = act
		act.OnTriggered(func() {
			activeColorScheme = id
			apply()
			if colorSchemeCb != nil {
				colorSchemeCb(id)
			}
		})
	}

	addChoice("system", "System Default", func() { applyResolvedTheme(platformPrefersDark()) })
	addChoice("dark", "Dark", func() { applyResolvedTheme(true) })
	addChoice("light", "Light", func() { applyResolvedTheme(false) })
}

func applyResolvedTheme(dark bool) {
	if applyingTheme {
		return
	}
	applyingTheme = true
	defer func() { applyingTheme = false }()

	st := qt.QApplication_Style()
	if st == nil || !strings.EqualFold(st.ObjectName(), "Fusion") {
		if fusion := qt.QStyleFactory_Create("Fusion"); fusion != nil {
			qt.QApplication_SetStyle(fusion)
			st = fusion
		}
	}

	var p *qt.QPalette
	if dark {
		p = buildDarkPalette(st)
	} else {
		p = buildLightPalette(st)
	}
	qt.QApplication_SetPalette(p)
	qt.QPixmapCache_Clear()
	appliedDark = dark
	themeApplied = true

	repolishAllWidgets()
}

func repolishAllWidgets() {
	for _, w := range qt.QApplication_AllWidgets() {
		if w == nil {
			continue
		}
		// Force QStyleSheetStyle to flush and re-resolve cached palette(...) colors.
		// QWidget::setStyleSheet is a no-op if the string is unchanged, so clear first.
		if qss := w.StyleSheet(); strings.Contains(qss, "palette(") {
			w.SetStyleSheet("")
			w.SetStyleSheet(qss)
		}
		if st := w.Style(); st != nil {
			st.Unpolish(w)
			st.Polish(w)
		}
		if w.IsVisible() {
			w.Update()
		}
	}
	// Defer DWM title-bar updates to the next event-loop tick so any open
	// Color Scheme popup menu has closed, and skip non-decorated popups/tooltips.
	mainthread.Start(func() {
		for _, w := range qt.QApplication_TopLevelWidgets() {
			if isDecoratedWindow(w) {
				applyPlatformTitleBar(w.WinId(), appliedDark)
			}
		}
	})
}

func buildDarkPalette(st *qt.QStyle) *qt.QPalette {
	var p *qt.QPalette
	if st != nil {
		p = st.StandardPalette()
	} else {
		p = qt.NewQPalette()
	}
	setRole := func(role qt.QPalette__ColorRole, r, g, b int) {
		p.SetColor2(role, qt.QColor_FromRgb2(r, g, b))
	}
	setRole(qt.QPalette__Window, 32, 33, 37)
	setRole(qt.QPalette__WindowText, 240, 242, 245)
	setRole(qt.QPalette__Base, 24, 25, 29)
	setRole(qt.QPalette__AlternateBase, 40, 42, 48)
	setRole(qt.QPalette__ToolTipBase, 42, 44, 50)
	setRole(qt.QPalette__ToolTipText, 240, 242, 245)
	setRole(qt.QPalette__Text, 240, 242, 245)
	setRole(qt.QPalette__PlaceholderText, 146, 152, 165)
	setRole(qt.QPalette__Button, 46, 48, 55)
	setRole(qt.QPalette__ButtonText, 240, 242, 245)
	setRole(qt.QPalette__BrightText, 255, 255, 255)
	setRole(qt.QPalette__Light, 72, 75, 84)
	setRole(qt.QPalette__Midlight, 58, 61, 69)
	setRole(qt.QPalette__Mid, 66, 69, 78)
	setRole(qt.QPalette__Dark, 20, 21, 25)
	setRole(qt.QPalette__Shadow, 12, 13, 16)
	setRole(qt.QPalette__Highlight, 61, 174, 233)
	setRole(qt.QPalette__HighlightedText, 255, 255, 255)
	setRole(qt.QPalette__Link, 88, 196, 255)
	setRole(qt.QPalette__LinkVisited, 156, 130, 255)

	disText := qt.QColor_FromRgb2(118, 123, 134)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__WindowText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Text, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__ButtonText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Base, qt.QColor_FromRgb2(28, 29, 33))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Button, qt.QColor_FromRgb2(38, 40, 46))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Highlight, qt.QColor_FromRgb2(56, 62, 72))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__HighlightedText, qt.QColor_FromRgb2(140, 145, 156))
	return p
}

func buildLightPalette(st *qt.QStyle) *qt.QPalette {
	var p *qt.QPalette
	if st != nil {
		p = st.StandardPalette()
	} else {
		p = qt.NewQPalette()
	}
	setRole := func(role qt.QPalette__ColorRole, r, g, b int) {
		p.SetColor2(role, qt.QColor_FromRgb2(r, g, b))
	}
	setRole(qt.QPalette__Window, 243, 244, 246)
	setRole(qt.QPalette__WindowText, 24, 24, 27)
	setRole(qt.QPalette__Base, 255, 255, 255)
	setRole(qt.QPalette__AlternateBase, 238, 240, 243)
	setRole(qt.QPalette__ToolTipBase, 255, 255, 255)
	setRole(qt.QPalette__ToolTipText, 24, 24, 27)
	setRole(qt.QPalette__Text, 24, 24, 27)
	setRole(qt.QPalette__PlaceholderText, 107, 114, 128)
	setRole(qt.QPalette__Button, 236, 238, 241)
	setRole(qt.QPalette__ButtonText, 24, 24, 27)
	setRole(qt.QPalette__BrightText, 255, 255, 255)
	setRole(qt.QPalette__Light, 255, 255, 255)
	setRole(qt.QPalette__Midlight, 245, 246, 248)
	setRole(qt.QPalette__Mid, 203, 207, 214)
	setRole(qt.QPalette__Dark, 166, 171, 180)
	setRole(qt.QPalette__Shadow, 120, 125, 134)
	setRole(qt.QPalette__Highlight, 0, 103, 192)
	setRole(qt.QPalette__HighlightedText, 255, 255, 255)
	setRole(qt.QPalette__Link, 0, 103, 192)
	setRole(qt.QPalette__LinkVisited, 102, 51, 153)

	disText := qt.QColor_FromRgb2(150, 155, 165)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__WindowText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Text, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__ButtonText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Base, qt.QColor_FromRgb2(246, 247, 249))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Button, qt.QColor_FromRgb2(240, 241, 244))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Highlight, qt.QColor_FromRgb2(195, 205, 218))
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__HighlightedText, qt.QColor_FromRgb2(245, 246, 248))
	return p
}

// ShowAboutDialog opens a native Qt About dialog with license and component
// credits.
func ShowAboutDialog(parent *qt.QWidget) {
	metaMu.RLock()
	meta := appMeta
	metaMu.RUnlock()

	dlg := qt.NewQDialog(parent)
	dlg.SetAttribute(qt.WA_DeleteOnClose)
	dlg.SetWindowTitle("About " + meta.displayName)
	dlg.SetMinimumWidth(460)

	iconLabel := qt.NewQLabel2()
	if winIcon := qt.QGuiApplication_WindowIcon(); winIcon != nil && !winIcon.IsNull() {
		iconLabel.SetPixmap(winIcon.PixmapWithExtent(56))
	}

	titleLabel := qt.NewQLabel3(fmt.Sprintf("%s %s", meta.displayName, meta.version))
	titleLabel.SetStyleSheet("font-size: 14pt; font-weight: bold;")
	summaryLabel := qt.NewQLabel3(meta.summary)
	summaryLabel.SetWordWrap(true)

	headerMeta := qt.NewQVBoxLayout2()
	headerMeta.AddWidget(titleLabel.QWidget)
	headerMeta.AddWidget(summaryLabel.QWidget)

	header := qt.NewQHBoxLayout2()
	header.SetSpacing(12)
	header.AddWidget(iconLabel.QWidget)
	header.AddLayout2(headerMeta.QLayout, 1)

	homepageHTML := html.EscapeString(meta.homepage)
	if u, err := url.Parse(meta.homepage); err == nil && u.Scheme == "https" && u.Host != "" {
		homepageHTML = fmt.Sprintf(`<a href="%[1]s">%[1]s</a>`, homepageHTML)
	}
	body := qt.NewQLabel3(fmt.Sprintf(
		"<p><b>License:</b> GNU General Public License v3.0 or later (GPL-3.0-or-later)</p>"+
			"<p><b>Platform:</b> %s/%s (Qt 6)</p>"+
			"<p><b>Homepage:</b> %s</p>"+
			"<p><b>Third-party components:</b></p>"+
			"<ul>"+
			"<li><b>go-librespot</b> (GPL-3.0) — In-process Spotify Connect playback engine</li>"+
			"<li><b>MIQT</b> (MIT) — Go bindings for Qt 6 Widgets</li>"+
			"<li><b>golang.org/x/sync</b> (BSD-3-Clause) — Singleflight deduplication</li>"+
			"<li><b>LRCLIB</b> (MIT) — Open synced and plain lyrics service</li>"+
			"</ul>",
		html.EscapeString(runtime.GOOS),
		html.EscapeString(runtime.GOARCH),
		homepageHTML,
	))
	body.SetWordWrap(true)
	body.SetTextFormat(qt.RichText)
	body.SetOpenExternalLinks(true)

	closeBtn := qt.NewQPushButton3("Close")
	closeBtn.OnClicked(func() { dlg.Accept() })
	btnRow := qt.NewQHBoxLayout2()
	btnRow.AddStretch()
	btnRow.AddWidget(closeBtn.QWidget)

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(16, 16, 16, 16)
	layout.SetSpacing(12)
	layout.AddLayout(header.QLayout)
	layout.AddWidget(body.QWidget)
	layout.AddLayout(btnRow.QLayout)
	dlg.SetLayout(layout.QLayout)
	dlg.Show()
	SyncWindowTitleBar(dlg.QWidget)
}

// Notify displays a Windows 11 / desktop notification via the active system
// tray icon when available.
func Notify(_, title, text, _ string, imageData []byte) {
	trayMu.Lock()
	tray := activeTray
	trayMu.Unlock()
	if tray == nil || !tray.IsVisible() {
		return
	}

	if len(imageData) > 0 {
		pix := qt.NewQPixmap()
		if pix.LoadFromDataWithData(imageData) {
			ic := qt.NewQIcon2(pix)
			tray.ShowMessage3(title, text, ic, 5000)
			ic.Delete()
			pix.Delete()
			return
		}
		pix.Delete()
	}
	if winIcon := qt.QGuiApplication_WindowIcon(); winIcon != nil && !winIcon.IsNull() {
		tray.ShowMessage3(title, text, winIcon, 5000)
		return
	}
	tray.ShowMessage2(title, text)
}

// MessageType matches KMessageWidget::MessageType.
type MessageType int

const (
	MessagePositive    MessageType = 0
	MessageInformation MessageType = 1
	MessageWarning     MessageType = 2
	MessageError       MessageType = 3
)

// MessageWidget is a styled, dismissible notification banner.
type MessageWidget struct {
	frame *qt.QFrame
	label *qt.QLabel
}

func NewMessageWidget(parent *qt.QWidget, layout *qt.QBoxLayout, insertIndex int) *MessageWidget {
	frame := qt.NewQFrame(parent)
	frame.SetFrameShape(qt.QFrame__StyledPanel)

	label := qt.NewQLabel2()
	label.SetWordWrap(true)
	label.SetStyleSheet("background: transparent; border: none;")

	closeBtn := qt.NewQToolButton2()
	closeBtn.SetText("×")
	closeBtn.SetAutoRaise(true)
	closeBtn.SetToolTip("Dismiss")
	closeBtn.OnClicked(func() { frame.Hide() })

	row := qt.NewQHBoxLayout2()
	row.SetContentsMargins(10, 6, 8, 6)
	row.SetSpacing(8)
	row.AddWidget2(label.QWidget, 1)
	row.AddWidget(closeBtn.QWidget)
	frame.SetLayout(row.QLayout)
	frame.Hide()

	if layout != nil {
		if insertIndex >= 0 {
			layout.InsertWidget(insertIndex, frame.QWidget)
		} else {
			layout.AddWidget(frame.QWidget)
		}
	}
	return &MessageWidget{frame: frame, label: label}
}

func (m *MessageWidget) Show(typ MessageType, text string) {
	if m == nil || m.frame == nil {
		return
	}
	dark := m.frame.Palette().ColorWithCr(qt.QPalette__Window).Lightness() < 128
	var border, bg string
	switch typ {
	case MessagePositive:
		border = "#2ecc71"
		bg = "rgba(46, 204, 113, 36)"
	case MessageWarning:
		border = "#f0b429"
		bg = "rgba(240, 180, 41, 36)"
	case MessageError:
		border = "#e74c3c"
		bg = "rgba(231, 76, 60, 42)"
	default:
		border = "#3daee9"
		bg = "rgba(61, 174, 233, 36)"
	}
	if !dark {
		switch typ {
		case MessagePositive:
			border = "#1e874b"
		case MessageWarning:
			border = "#b87a00"
		case MessageError:
			border = "#c0392b"
		default:
			border = "#0067c0"
		}
	}
	m.frame.SetStyleSheet(fmt.Sprintf(
		"QFrame { background: %s; border: 1px solid %s; border-left: 3px solid %s; border-radius: 5px; }",
		bg, border, border))
	m.label.SetText(text)
	m.frame.Show()
}

func (m *MessageWidget) Hide() {
	if m == nil || m.frame == nil {
		return
	}
	m.frame.Hide()
}

// SNIStatus matches KStatusNotifierItem::ItemStatus.
type SNIStatus int

const (
	SNIPassive        SNIStatus = 0
	SNIActive         SNIStatus = 1
	SNINeedsAttention SNIStatus = 2
)

// SNICallbacks holds the callbacks triggered by a system tray icon.
type SNICallbacks struct {
	OnActivate          func()
	OnSecondaryActivate func()
	OnScroll            func(delta int, vertical bool)
}

// StatusNotifierItem wraps QSystemTrayIcon for Windows 11 and other non-KDE
// desktops.
type StatusNotifierItem struct {
	tray *qt.QSystemTrayIcon
}

func NewStatusNotifierItem(_ string, parent *qt.QObject, icon *qt.QIcon, menu *qt.QMenu, cb SNICallbacks) *StatusNotifierItem {
	tray := qt.NewQSystemTrayIcon4(icon, parent)
	if menu != nil {
		tray.SetContextMenu(menu)
	}
	tray.SetToolTip("Tenebraefy")
	tray.OnActivated(func(reason qt.QSystemTrayIcon__ActivationReason) {
		switch reason {
		case qt.QSystemTrayIcon__Trigger, qt.QSystemTrayIcon__DoubleClick:
			if cb.OnActivate != nil {
				cb.OnActivate()
			}
		case qt.QSystemTrayIcon__MiddleClick:
			if cb.OnSecondaryActivate != nil {
				cb.OnSecondaryActivate()
			}
		}
	})
	tray.Show()

	trayMu.Lock()
	activeTray = tray
	trayMu.Unlock()

	return &StatusNotifierItem{tray: tray}
}

func (s *StatusNotifierItem) SetStatus(status SNIStatus) {
	if s == nil || s.tray == nil {
		return
	}
	s.tray.SetVisible(status != SNIPassive)
}

func (s *StatusNotifierItem) SetToolTip(icon *qt.QIcon, title, subtitle string) {
	if s == nil || s.tray == nil {
		return
	}
	if icon != nil && !icon.IsNull() {
		s.tray.SetIcon(icon)
	}
	tip := title
	if subtitle != "" {
		tip += "\n" + subtitle
	}
	s.tray.SetToolTip(tip)
}

func (s *StatusNotifierItem) Close() {
	if s == nil || s.tray == nil {
		return
	}
	trayMu.Lock()
	if activeTray == s.tray {
		activeTray = nil
	}
	trayMu.Unlock()

	s.tray.Hide()
	s.tray.Delete()
	s.tray = nil
}
