//go:build linux

package visualizer

/*
#cgo pkg-config: Qt6OpenGLWidgets Qt6OpenGL Qt6Widgets Qt6Gui Qt6Core
#cgo CXXFLAGS: -std=c++17
#include "gl_linux.h"
*/
import "C"

import (
	"strings"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

type glLinuxRenderer struct {
	ptr    unsafe.Pointer
	widget *qt.QWidget
}

func newGPURenderer(parent *qt.QWidget) Renderer {
	var p unsafe.Pointer
	if parent != nil {
		p = parent.UnsafePointer()
	}
	ptr := C.viz_gl_create(p)
	if ptr == nil {
		return nil
	}
	return &glLinuxRenderer{
		ptr:    ptr,
		widget: qt.UnsafeNewQWidget(ptr),
	}
}

func (r *glLinuxRenderer) Widget() *qt.QWidget { return r.widget }

func (r *glLinuxRenderer) BackendName() string {
	if r.ptr == nil {
		return "OpenGL GPU"
	}
	var buf [256]C.char
	C.viz_gl_renderer_name(r.ptr, &buf[0], 256)
	name := strings.TrimSpace(C.GoString(&buf[0]))
	if name == "" {
		return "OpenGL GPU"
	}
	if strings.Contains(strings.ToLower(name), "zink") {
		return "Vulkan (Zink) · " + name
	}
	return "OpenGL GPU · " + name
}

func (r *glLinuxRenderer) Render(frame *Frame, mode Mode, dark bool) {
	if r.ptr == nil || r.widget == nil || !r.widget.IsVisible() {
		return
	}
	var f C.VizGLFrame
	f.time = C.float(frame.Time)
	f.beat = C.float(frame.BeatEnergy)
	f.mode = C.int(mode)
	if dark {
		f.dark = 1
	}
	for i := 0; i < BarCount; i++ {
		f.bars[i] = C.float(frame.Bars[i])
		f.peaks[i] = C.float(frame.Peaks[i])
	}
	for i := 0; i < WavePoints; i++ {
		f.wave[i] = C.float(frame.Wave[i])
	}
	C.viz_gl_update(r.ptr, &f)
}

func (r *glLinuxRenderer) Close() {
	// Owned by the parent Qt layout/widget hierarchy.
	r.ptr = nil
}
