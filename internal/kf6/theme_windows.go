//go:build windows

package kf6

import (
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	dwmwaUseImmersiveDarkMode          = 20
	dwmwaUseImmersiveDarkModeBefore20H1 = 19

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
)

var (
	dwmapiDLL               = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttr    = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	user32DLL               = windows.NewLazySystemDLL("user32.dll")
	procSetWindowPos        = user32DLL.NewProc("SetWindowPos")
)

// platformPrefersDark reads Windows's AppsUseLightTheme preference so System
// Default accurately tracks Windows 11 Dark and Light modes live.
func platformPrefersDark() bool {
	k, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`,
		registry.QUERY_VALUE,
	)
	if err == nil {
		defer k.Close()
		if val, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil {
			return val == 0
		}
	}
	if p := qt.QGuiApplication_Palette(); p != nil {
		return p.ColorWithCr(qt.QPalette__Window).Lightness() < 128
	}
	return false
}

// applyPlatformTitleBar toggles Windows 10/11's native dark title bar frame
// (DWMWA_USE_IMMERSIVE_DARK_MODE) so the window chrome matches the active theme.
func applyPlatformTitleBar(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}
	var flag int32
	if dark {
		flag = 1
	}
	hr, _, _ := procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&flag)),
		unsafe.Sizeof(flag),
	)
	if hr != 0 {
		_, _, _ = procDwmSetWindowAttr.Call(
			hwnd,
			dwmwaUseImmersiveDarkModeBefore20H1,
			uintptr(unsafe.Pointer(&flag)),
			unsafe.Sizeof(flag),
		)
	}
	_, _, _ = procSetWindowPos.Call(
		hwnd, 0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged,
	)
}
