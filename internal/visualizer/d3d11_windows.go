//go:build windows

package visualizer

/*
#cgo CXXFLAGS: -std=c++17
#include "d3d11_windows.h"
*/
import "C"

import (
	"strings"

	qt "github.com/mappu/miqt/qt6"
)

type d3d11Renderer struct {
	widget  *qt.QWidget
	gpu     *C.VizD3D11
	backend string
	lastW   int
	lastH   int
}

func newGPURenderer(parent *qt.QWidget) Renderer {
	w := qt.NewQWidget(parent)
	w.SetAttribute(qt.WA_NativeWindow)
	w.SetAttribute(qt.WA_NoSystemBackground)
	w.SetAttribute(qt.WA_OpaquePaintEvent)
	// Let D3D11 exclusively own the native child HWND surface without Qt's
	// backing-store repaint manager flushing over the swapchain.
	w.SetUpdatesEnabled(false)
	w.SetSizePolicy2(qt.QSizePolicy__Expanding, qt.QSizePolicy__Expanding)
	w.SetMinimumSize2(160, 120)

	hwnd := w.WinId()
	if hwnd == 0 {
		w.Delete()
		return nil
	}

	var nameBuf [256]C.char
	gpu := C.viz_d3d11_create(C.uintptr_t(hwnd), 64, 64, &nameBuf[0], 256)
	if gpu == nil {
		w.Delete()
		return nil
	}

	adapter := strings.TrimSpace(C.GoString(&nameBuf[0]))
	backend := "Direct3D 11"
	if adapter != "" {
		backend = "Direct3D 11 · " + adapter
	}

	r := &d3d11Renderer{
		widget:  w,
		gpu:     gpu,
		backend: backend,
		lastW:   64,
		lastH:   64,
	}

	// Suppress Qt's default raster paint so D3D11 owns the child HWND surface.
	w.OnPaintEvent(func(_ func(*qt.QPaintEvent), event *qt.QPaintEvent) {
		event.Accept()
	})
	w.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		r.syncSize()
	})

	return r
}

func (r *d3d11Renderer) Widget() *qt.QWidget { return r.widget }
func (r *d3d11Renderer) BackendName() string { return r.backend }

func (r *d3d11Renderer) syncSize() (int, int) {
	if r.gpu == nil || r.widget == nil {
		return 0, 0
	}
	dpr := r.widget.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	pxW := max(int(float64(r.widget.Width())*dpr+0.5), 16)
	pxH := max(int(float64(r.widget.Height())*dpr+0.5), 16)
	if pxW != r.lastW || pxH != r.lastH {
		r.lastW = pxW
		r.lastH = pxH
		C.viz_d3d11_resize(r.gpu, C.int(pxW), C.int(pxH))
	}
	return pxW, pxH
}

func (r *d3d11Renderer) Render(frame *Frame, mode Mode, dark bool) {
	if r.gpu == nil || r.widget == nil || !r.widget.IsVisible() {
		return
	}
	pxW, pxH := r.syncSize()
	if pxW < 16 || pxH < 16 {
		return
	}

	var data C.VizFrameData
	data.resX = C.float(pxW)
	data.resY = C.float(pxH)
	data.time = C.float(frame.Time)
	data.beat = C.float(frame.BeatEnergy)
	data.mode = C.float(mode)
	if dark {
		data.dark = 1
	}
	for i := 0; i < BarCount; i++ {
		data.bars[i] = C.float(frame.Bars[i])
		data.peaks[i] = C.float(frame.Peaks[i])
	}
	for i := 0; i < WavePoints; i++ {
		data.wave[i] = C.float(frame.Wave[i])
	}
	C.viz_d3d11_render(r.gpu, &data)
}

func (r *d3d11Renderer) Close() {
	if r.gpu != nil {
		C.viz_d3d11_destroy(r.gpu)
		r.gpu = nil
	}
}
