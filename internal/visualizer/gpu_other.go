//go:build !windows && !linux

package visualizer

import qt "github.com/mappu/miqt/qt6"

func newGPURenderer(*qt.QWidget) Renderer {
	return nil
}
