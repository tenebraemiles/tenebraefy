//go:build !windows && (!linux || nokf6)

package kf6

import qt "github.com/mappu/miqt/qt6"

func platformPrefersDark() bool {
	if p := qt.QGuiApplication_Palette(); p != nil {
		return p.ColorWithCr(qt.QPalette__Window).Lightness() < 128
	}
	return false
}

func applyPlatformTitleBar(uintptr, bool) {}

func applyPlatformPopupCorners(uintptr) {}
