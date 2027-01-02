package visualizer

import qt "github.com/mappu/miqt/qt6"

// Renderer displays analyzed audio frames inside a Qt widget, using hardware
// GPU acceleration when available and falling back to CPU QPainter rendering.
type Renderer interface {
	Widget() *qt.QWidget
	Render(frame *Frame, mode Mode, dark bool)
	BackendName() string
	Close()
}

// NewRenderer creates the best available hardware-accelerated visualizer
// renderer for the current platform:
//   - Linux:   Vulkan -> OpenGL -> Software
//   - Windows: Direct3D 12 -> Vulkan -> OpenGL -> Software
//
// Automatically falls back to a 60 FPS QPainter software renderer if no
// hardware GPU backend is available.
func NewRenderer(parent *qt.QWidget) Renderer {
	if r := newGPURenderer(parent); r != nil {
		return r
	}
	return NewSoftwareRenderer(parent)
}
