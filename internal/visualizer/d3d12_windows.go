//go:build windows

package visualizer

/*
#cgo CXXFLAGS: -std=c++17
#include "d3d12_windows.h"
*/
import "C"

import (
	"strings"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

type d3d12Renderer struct {
	label   *qt.QLabel
	gpu     *C.VizD3D12
	backend string
	buf     []byte
}

func newD3D12Renderer(parent *qt.QWidget) Renderer {
	var nameBuf [256]C.char
	gpu := C.viz_d3d12_create(&nameBuf[0], 256)
	if gpu == nil {
		return nil
	}

	adapter := strings.TrimSpace(C.GoString(&nameBuf[0]))
	backend := "Direct3D 12"
	if adapter != "" {
		backend = "Direct3D 12 · " + adapter
	}

	lbl := qt.NewQLabel(parent)
	lbl.SetAlignment(qt.AlignCenter)
	lbl.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Ignored)
	lbl.SetMinimumSize2(160, 120)

	return &d3d12Renderer{
		label:   lbl,
		gpu:     gpu,
		backend: backend,
	}
}

func (r *d3d12Renderer) Widget() *qt.QWidget { return r.label.QWidget }
func (r *d3d12Renderer) BackendName() string { return r.backend }

func (r *d3d12Renderer) Render(frame *Frame, mode Mode, dark bool) {
	if r.gpu == nil || r.label == nil || !r.label.IsVisible() {
		return
	}
	w := r.label.Width()
	h := r.label.Height()
	if w < 16 || h < 16 {
		return
	}
	dpr := r.label.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	renderDPR := min(dpr, 1.5)
	pxW := max(int(float64(w)*renderDPR+0.5), 16)
	pxH := max(int(float64(h)*renderDPR+0.5), 16)
	stride := pxW * 4
	need := stride * pxH
	if cap(r.buf) < need {
		r.buf = make([]byte, need)
	} else {
		r.buf = r.buf[:need]
	}

	var data C.VizD3D12FrameData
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

	ok := C.viz_d3d12_render_bgra(
		r.gpu,
		&data,
		C.int(pxW),
		C.int(pxH),
		(*C.uint8_t)(unsafe.Pointer(&r.buf[0])),
		C.int(stride),
	)
	if ok == 0 {
		return
	}

	img := qt.NewQImage6(&r.buf[0], pxW, pxH, int64(stride), qt.QImage__Format_RGB32)
	// QPixmap_FromImage already attaches GoGC() in MIQT — never call Delete() on pix.
	pix := qt.QPixmap_FromImage(img)
	img.Delete()
	pix.SetDevicePixelRatio(renderDPR)
	r.label.SetPixmap(pix)
}

func (r *d3d12Renderer) Close() {
	if r.gpu != nil {
		C.viz_d3d12_destroy(r.gpu)
		r.gpu = nil
	}
	r.buf = nil
}

func vizD3D12CreateForTest(nameBuf *[256]byte) *C.VizD3D12 {
	return C.viz_d3d12_create((*C.char)(unsafe.Pointer(&nameBuf[0])), 256)
}

func vizD3D12RenderForTest(gpu *C.VizD3D12, frame *Frame, mode Mode, dark bool, w, h int, buf []byte) bool {
	var data C.VizD3D12FrameData
	data.resX = C.float(w)
	data.resY = C.float(h)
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
	return C.viz_d3d12_render_bgra(gpu, &data, C.int(w), C.int(h), (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(w*4)) != 0
}

func vizD3D12DestroyForTest(gpu *C.VizD3D12) {
	C.viz_d3d12_destroy(gpu)
}
