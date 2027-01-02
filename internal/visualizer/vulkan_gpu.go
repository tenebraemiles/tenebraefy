//go:build linux || windows

package visualizer

/*
#cgo CXXFLAGS: -std=c++17
#cgo linux LDFLAGS: -ldl
#include "vulkan_gpu.h"
*/
import "C"

import (
	"strings"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

type vulkanRenderer struct {
	label   *qt.QLabel
	gpu     *C.VizVulkan
	backend string
	buf     []byte
}

func newVulkanRenderer(parent *qt.QWidget) Renderer {
	var nameBuf [256]C.char
	gpu := C.viz_vk_create(&nameBuf[0], 256)
	if gpu == nil {
		return nil
	}

	devName := strings.TrimSpace(C.GoString(&nameBuf[0]))
	backend := "Vulkan"
	if devName != "" {
		backend = "Vulkan · " + devName
	}

	lbl := qt.NewQLabel(parent)
	lbl.SetAlignment(qt.AlignCenter)
	lbl.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Ignored)
	lbl.SetMinimumSize2(160, 120)

	return &vulkanRenderer{
		label:   lbl,
		gpu:     gpu,
		backend: backend,
	}
}

func (r *vulkanRenderer) Widget() *qt.QWidget { return r.label.QWidget }
func (r *vulkanRenderer) BackendName() string { return r.backend }

func (r *vulkanRenderer) Render(frame *Frame, mode Mode, dark bool) {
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

	var data C.VizVulkanFrameData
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

	ok := C.viz_vk_render_bgra(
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

func (r *vulkanRenderer) Close() {
	if r.gpu != nil {
		C.viz_vk_destroy(r.gpu)
		r.gpu = nil
	}
	r.buf = nil
}

func vizVulkanCreateForTest(nameBuf *[256]byte) *C.VizVulkan {
	return C.viz_vk_create((*C.char)(unsafe.Pointer(&nameBuf[0])), 256)
}

func vizVulkanRenderForTest(gpu *C.VizVulkan, frame *Frame, mode Mode, dark bool, w, h int, buf []byte) bool {
	var data C.VizVulkanFrameData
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
	return C.viz_vk_render_bgra(gpu, &data, C.int(w), C.int(h), (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(w*4)) != 0
}

func vizVulkanDestroyForTest(gpu *C.VizVulkan) {
	C.viz_vk_destroy(gpu)
}
