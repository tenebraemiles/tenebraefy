//go:build windows

package visualizer

import (
	"math"
	"testing"
)

func TestD3D12OffscreenGPUShaderRender(t *testing.T) {
	var nameBuf [256]byte
	gpu := vizD3D12CreateForTest(&nameBuf)
	if gpu == nil {
		t.Skip("no hardware Direct3D 12 device available in this environment")
	}
	defer vizD3D12DestroyForTest(gpu)

	a := NewAnalyzer()
	pcm := make([]float32, FFTSize)
	for i := range pcm {
		sec := float64(i) / SampleRate
		pcm[i] = float32(
			0.40*math.Sin(2*math.Pi*65*sec) +
				0.30*math.Sin(2*math.Pi*260*sec) +
				0.28*math.Sin(2*math.Pi*1200*sec) +
				0.22*math.Sin(2*math.Pi*5500*sec),
		)
	}
	var frame Frame
	for step := uint64(1); step <= 18; step++ {
		frame = a.Update(pcm, step*1024, 1.0/60.0, true)
	}

	const w, h = 640, 360
	buf := make([]byte, w*h*4)
	for _, mode := range []Mode{ModeNeonBars, ModeAuroraWave, ModeEclipseRadial} {
		if !vizD3D12RenderForTest(gpu, &frame, mode, true, w, h, buf) {
			t.Fatalf("mode %d: viz_d3d12_render_bgra failed", mode)
		}
		var bright int
		for i := 0; i < len(buf); i += 4 {
			if int(buf[i])+int(buf[i+1])+int(buf[i+2]) > 180 {
				bright++
			}
		}
		if bright < 500 {
			t.Fatalf("mode %d: expected glowing shader pixels, got only %d", mode, bright)
		}
	}
}
