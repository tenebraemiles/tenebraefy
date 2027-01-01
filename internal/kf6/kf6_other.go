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
	metaMu         sync.RWMutex
	appMeta        appMetadata
	defaultStyle   string
	defaultPalette *qt.QPalette

	trayMu     sync.Mutex
	activeTray *qt.QSystemTrayIcon
)

// InitTheme is a no-op outside Linux; Qt 6 uses the platform theme directly.
func InitTheme() {}

// InitStyle captures the native Windows 11 / platform style and palette so the
// Color Scheme menu can switch cleanly between System Default, Dark, and Light.
func InitStyle() {
	if s := qt.QApplication_Style(); s != nil {
		defaultStyle = s.ObjectName()
	}
	if p := qt.QApplication_Palette(nil); p != nil {
		defaultPalette = qt.NewQPalette7(p)
	}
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

// AddColorSchemeMenu inserts a Color Scheme submenu (System Default, Dark,
// Light) into menu.
func AddColorSchemeMenu(menu *qt.QMenu, parent *qt.QObject) {
	if menu == nil {
		return
	}
	sub := menu.AddMenuWithTitle("Color Scheme")
	group := qt.NewQActionGroup(parent)
	group.SetExclusive(true)

	addChoice := func(label string, checked bool, apply func()) {
		act := sub.AddActionWithText(label)
		act.SetCheckable(true)
		act.SetChecked(checked)
		group.AddAction(act)
		act.OnTriggered(apply)
	}

	addChoice("System Default", true, applySystemPalette)
	addChoice("Dark", false, applyDarkPalette)
	addChoice("Light", false, applyLightPalette)
}

func applySystemPalette() {
	if defaultStyle != "" {
		if st := qt.QStyleFactory_Create(defaultStyle); st != nil {
			qt.QApplication_SetStyle(st)
		}
	}
	if defaultPalette != nil {
		qt.QApplication_SetPalette(defaultPalette)
	}
}

func applyDarkPalette() {
	if st := qt.QStyleFactory_Create("Fusion"); st != nil {
		qt.QApplication_SetStyle(st)
	}
	p := qt.NewQPalette()
	defer p.Delete()
	setRole := func(role qt.QPalette__ColorRole, r, g, b int) {
		p.SetColor2(role, qt.QColor_FromRgb2(r, g, b))
	}
	setRole(qt.QPalette__Window, 30, 31, 34)
	setRole(qt.QPalette__WindowText, 240, 242, 245)
	setRole(qt.QPalette__Base, 24, 25, 28)
	setRole(qt.QPalette__AlternateBase, 42, 44, 49)
	setRole(qt.QPalette__ToolTipBase, 36, 38, 43)
	setRole(qt.QPalette__ToolTipText, 240, 242, 245)
	setRole(qt.QPalette__Text, 240, 242, 245)
	setRole(qt.QPalette__PlaceholderText, 148, 154, 166)
	setRole(qt.QPalette__Button, 45, 47, 52)
	setRole(qt.QPalette__ButtonText, 240, 242, 245)
	setRole(qt.QPalette__BrightText, 255, 255, 255)
	setRole(qt.QPalette__Mid, 68, 71, 79)
	setRole(qt.QPalette__Dark, 20, 21, 24)
	setRole(qt.QPalette__Highlight, 61, 174, 233)
	setRole(qt.QPalette__HighlightedText, 255, 255, 255)
	setRole(qt.QPalette__Link, 76, 194, 255)
	disText := qt.QColor_FromRgb2(122, 127, 138)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__WindowText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Text, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__ButtonText, disText)
	qt.QApplication_SetPalette(p)
}

func applyLightPalette() {
	if st := qt.QStyleFactory_Create("Fusion"); st != nil {
		qt.QApplication_SetStyle(st)
	}
	p := qt.NewQPalette()
	defer p.Delete()
	setRole := func(role qt.QPalette__ColorRole, r, g, b int) {
		p.SetColor2(role, qt.QColor_FromRgb2(r, g, b))
	}
	setRole(qt.QPalette__Window, 243, 243, 243)
	setRole(qt.QPalette__WindowText, 28, 28, 30)
	setRole(qt.QPalette__Base, 255, 255, 255)
	setRole(qt.QPalette__AlternateBase, 235, 237, 240)
	setRole(qt.QPalette__ToolTipBase, 255, 255, 255)
	setRole(qt.QPalette__ToolTipText, 28, 28, 30)
	setRole(qt.QPalette__Text, 28, 28, 30)
	setRole(qt.QPalette__PlaceholderText, 110, 114, 122)
	setRole(qt.QPalette__Button, 236, 236, 236)
	setRole(qt.QPalette__ButtonText, 28, 28, 30)
	setRole(qt.QPalette__BrightText, 0, 0, 0)
	setRole(qt.QPalette__Mid, 198, 200, 204)
	setRole(qt.QPalette__Highlight, 0, 103, 192)
	setRole(qt.QPalette__HighlightedText, 255, 255, 255)
	setRole(qt.QPalette__Link, 0, 103, 192)
	disText := qt.QColor_FromRgb2(148, 152, 160)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__WindowText, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__Text, disText)
	p.SetColor(qt.QPalette__Disabled, qt.QPalette__ButtonText, disText)
	qt.QApplication_SetPalette(p)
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
