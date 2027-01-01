//go:build linux && !nokf6

// Package kf6 provides native KDE Frameworks 6 (KF6) integration on top of
// Qt 6: KIconTheme, KStyleManager, KAboutData, KAboutApplicationDialog,
// KColorSchemeManager/KColorSchemeMenu, KCrash, KDBusService, KNotification,
// KMessageWidget, and KStatusNotifierItem.
package kf6

/*
#cgo pkg-config: Qt6Widgets Qt6Gui Qt6Core
#cgo CXXFLAGS: -std=c++17 -I/usr/include/KF6/KCoreAddons -I/usr/include/KF6/KIconThemes -I/usr/include/KF6/KColorScheme -I/usr/include/KF6/KConfigCore -I/usr/include/KF6/KConfigWidgets -I/usr/include/KF6/KNotifications -I/usr/include/KF6/KStatusNotifierItem -I/usr/include/KF6/KWidgetsAddons -I/usr/include/KF6/KXmlGui -I/usr/include/KF6/KDBusAddons -I/usr/include/KF6/KCrash
#cgo LDFLAGS: -lKF6CoreAddons -lKF6IconThemes -lKF6ColorScheme -lKF6ConfigCore -lKF6ConfigWidgets -lKF6Notifications -lKF6StatusNotifierItem -lKF6WidgetsAddons -lKF6XmlGui -lKF6DBusAddons -lKF6Crash
#include <stdlib.h>
#include "kf6.h"
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

// InitTheme initializes the KDE Breeze/user icon theme. Call before
// qt.NewQApplication so Qt resolves KDE theme icons from startup.
func InitTheme() {
	C.kf6_init_theme()
}

// InitStyle initializes the KDE Plasma widget style (KStyleManager). Call
// right after qt.NewQApplication.
func InitStyle() {
	C.kf6_init_style()
}

// InitApp configures KAboutData and initializes KCrash.
func InitApp(component, displayName, version, summary, homepage, orgDomain string) {
	cComp := C.CString(component)
	cDisp := C.CString(displayName)
	cVer := C.CString(version)
	cSum := C.CString(summary)
	cHome := C.CString(homepage)
	cOrg := C.CString(orgDomain)
	defer C.free(unsafe.Pointer(cComp))
	defer C.free(unsafe.Pointer(cDisp))
	defer C.free(unsafe.Pointer(cVer))
	defer C.free(unsafe.Pointer(cSum))
	defer C.free(unsafe.Pointer(cHome))
	defer C.free(unsafe.Pointer(cOrg))

	C.kf6_init_about(cComp, cDisp, cVer, cSum, cHome, cOrg)
}

// DBusService enforces a single running instance via KDBusService::Unique and
// invokes onActivate whenever a second launch asks to focus the window.
type DBusService struct {
	ptr    unsafe.Pointer
	handle cgo.Handle
}

func NewDBusService(onActivate func()) *DBusService {
	h := cgo.NewHandle(onActivate)
	ptr := C.kf6_dbus_service_new(C.uintptr_t(h))
	return &DBusService{ptr: ptr, handle: h}
}

func (d *DBusService) Close() {
	if d == nil || d.ptr == nil {
		return
	}
	d.ptr = nil
	d.handle.Delete()
}

// AddColorSchemeMenu inserts KDE's native Color Scheme submenu (Breeze, Breeze
// Dark, user Plasma schemes) into menu.
func AddColorSchemeMenu(menu *qt.QMenu, parent *qt.QObject) {
	var p unsafe.Pointer
	if parent != nil {
		p = parent.UnsafePointer()
	}
	C.kf6_add_color_scheme_menu(menu.UnsafePointer(), p)
}

// SetColorSchemeCallback is a no-op on KDE Plasma because KColorSchemeManager
// manages and persists its own scheme selection.
func SetColorSchemeCallback(func(string)) {}

// ApplyColorScheme is a no-op on KDE Plasma.
func ApplyColorScheme(string) {}

// SyncSystemColorScheme is a no-op on KDE Plasma.
func SyncSystemColorScheme() {}

// SyncWindowTitleBar is a no-op on KDE Plasma (KWin handles window decoration
// colors natively).
func SyncWindowTitleBar(*qt.QWidget) {}

// StylePopupMenu is a no-op on KDE Plasma (Breeze / Plasma draws menus natively).
func StylePopupMenu(*qt.QMenu) {}

// SyncPopupCorners is a no-op on KDE Plasma.
func SyncPopupCorners(*qt.QWidget) {}

// ShowAboutDialog opens KDE's native KAboutApplicationDialog.
func ShowAboutDialog(parent *qt.QWidget) {
	var p unsafe.Pointer
	if parent != nil {
		p = parent.UnsafePointer()
	}
	C.kf6_show_about_dialog(p)
}

// Notify sends a native KDE Plasma desktop notification via KNotification.
// If imageData is non-empty and decodes as an image, it is shown alongside the
// notification; otherwise iconName is used.
func Notify(eventID, title, text, iconName string, imageData []byte) {
	cEv := C.CString(eventID)
	cTitle := C.CString(title)
	cText := C.CString(text)
	cIcon := C.CString(iconName)
	defer C.free(unsafe.Pointer(cEv))
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cText))
	defer C.free(unsafe.Pointer(cIcon))

	var dataPtr *C.uchar
	var dataLen C.int
	if len(imageData) > 0 {
		dataPtr = (*C.uchar)(unsafe.Pointer(&imageData[0]))
		dataLen = C.int(len(imageData))
	}
	C.kf6_notify(cEv, cTitle, cText, cIcon, dataPtr, dataLen)
}

// MessageType matches KMessageWidget::MessageType.
type MessageType int

const (
	MessagePositive    MessageType = 0
	MessageInformation MessageType = 1
	MessageWarning     MessageType = 2
	MessageError       MessageType = 3
)

// MessageWidget wraps KDE's animated KMessageWidget banner.
type MessageWidget struct {
	ptr unsafe.Pointer
}

// NewMessageWidget creates a KMessageWidget inserted into layout at
// insertIndex (or appended when insertIndex < 0).
func NewMessageWidget(parent *qt.QWidget, layout *qt.QBoxLayout, insertIndex int) *MessageWidget {
	var p, l unsafe.Pointer
	if parent != nil {
		p = parent.UnsafePointer()
	}
	if layout != nil {
		l = layout.UnsafePointer()
	}
	return &MessageWidget{ptr: C.kf6_message_widget_new(p, l, C.int(insertIndex))}
}

func (m *MessageWidget) Show(typ MessageType, text string) {
	if m == nil || m.ptr == nil {
		return
	}
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	C.kf6_message_widget_show(m.ptr, C.int(typ), cText)
}

func (m *MessageWidget) Hide() {
	if m == nil || m.ptr == nil {
		return
	}
	C.kf6_message_widget_hide(m.ptr)
}

// SNIStatus matches KStatusNotifierItem::ItemStatus.
type SNIStatus int

const (
	SNIPassive        SNIStatus = 0
	SNIActive         SNIStatus = 1
	SNINeedsAttention SNIStatus = 2
)

// SNICallbacks holds the callbacks triggered by a KStatusNotifierItem.
type SNICallbacks struct {
	OnActivate          func()
	OnSecondaryActivate func()
	OnScroll            func(delta int, vertical bool)
}

// StatusNotifierItem wraps KDE's native KStatusNotifierItem system tray icon
// (StatusNotifierItem D-Bus protocol, native on Wayland and X11).
type StatusNotifierItem struct {
	ptr    unsafe.Pointer
	handle cgo.Handle
}

func NewStatusNotifierItem(id string, parent *qt.QObject, icon *qt.QIcon, menu *qt.QMenu, cb SNICallbacks) *StatusNotifierItem {
	cID := C.CString(id)
	defer C.free(unsafe.Pointer(cID))

	var p, ic, mn unsafe.Pointer
	if parent != nil {
		p = parent.UnsafePointer()
	}
	if icon != nil {
		ic = icon.UnsafePointer()
	}
	if menu != nil {
		mn = menu.UnsafePointer()
	}

	h := cgo.NewHandle(cb)
	ptr := C.kf6_sni_new(cID, p, ic, mn, C.uintptr_t(h))
	return &StatusNotifierItem{ptr: ptr, handle: h}
}

func (s *StatusNotifierItem) SetStatus(status SNIStatus) {
	if s == nil || s.ptr == nil {
		return
	}
	C.kf6_sni_set_status(s.ptr, C.int(status))
}

func (s *StatusNotifierItem) SetToolTip(icon *qt.QIcon, title, subtitle string) {
	if s == nil || s.ptr == nil {
		return
	}
	cTitle := C.CString(title)
	cSub := C.CString(subtitle)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cSub))

	var ic unsafe.Pointer
	if icon != nil {
		ic = icon.UnsafePointer()
	}
	C.kf6_sni_set_tooltip(s.ptr, ic, cTitle, cSub)
}

func (s *StatusNotifierItem) Close() {
	if s == nil || s.ptr == nil {
		return
	}
	C.kf6_sni_delete(s.ptr)
	s.ptr = nil
	s.handle.Delete()
}

//export goKF6DBusActivate
func goKF6DBusActivate(handle C.uintptr_t) {
	if fn, ok := cgo.Handle(handle).Value().(func()); ok && fn != nil {
		fn()
	}
}

//export goKF6SNIActivate
func goKF6SNIActivate(handle C.uintptr_t) {
	if cb, ok := cgo.Handle(handle).Value().(SNICallbacks); ok && cb.OnActivate != nil {
		cb.OnActivate()
	}
}

//export goKF6SNISecondaryActivate
func goKF6SNISecondaryActivate(handle C.uintptr_t) {
	if cb, ok := cgo.Handle(handle).Value().(SNICallbacks); ok && cb.OnSecondaryActivate != nil {
		cb.OnSecondaryActivate()
	}
}

//export goKF6SNIScroll
func goKF6SNIScroll(handle C.uintptr_t, delta C.int, vertical C.bool) {
	if cb, ok := cgo.Handle(handle).Value().(SNICallbacks); ok && cb.OnScroll != nil {
		cb.OnScroll(int(delta), bool(vertical))
	}
}
