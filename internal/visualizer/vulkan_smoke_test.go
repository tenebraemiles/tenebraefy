//go:build linux || windows

package visualizer

import (
	"bytes"
	"math"
	"testing"
)

func TestVulkanOffscreenRenderSmoke(t *testing.T) {
	var name [256]byte
	gpu := vizVulkanCreateForTest(&name)
	if gpu == nil {
		t.Skip("no hardware Vulkan GPU available in this test environment")
	}
	defer vizVulkanDestroyForTest(gpu)

	devName := string(bytes.TrimRight(name[:], "\x00"))
	t.Logf("Vulkan hardware device: %s", devName)

	var frame Frame
	frame.Time = 1.5
	frame.BeatEnergy = 0.72
	for i := range frame.Bars {
		frame.Bars[i] = 0.35 + 0.55*float32(math.Abs(math.Sin(float64(i)*0.22)))
		frame.Peaks[i] = min(1.0, frame.Bars[i]+0.10)
	}
	for i := range frame.Wave {
		frame.Wave[i] = 0.5 * float32(math.Sin(float64(i)*0.2))
	}

	const w, h = 256, 144
	buf := make([]byte, w*h*4)

	for _, mode := range []Mode{ModeNeonBars, ModeAuroraWave, ModeEclipseRadial} {
		for i := range buf {
			buf[i] = 0
		}
		if !vizVulkanRenderForTest(gpu, &frame, mode, true, w, h, buf) {
			t.Fatalf("vizVulkanRenderForTest failed for mode %v", mode)
		}
		var nonZero, bright int
		for i := 0; i < len(buf); i += 4 {
			if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 0 {
				nonZero++
			}
			if buf[i] > 80 || buf[i+1] > 80 || buf[i+2] > 80 {
				bright++
			}
		}
		if nonZero < w*h/2 || bright < 100 {
			t.Fatalf("mode %v rendered unexpectedly dark/empty frame: nonZero=%d bright=%d", mode, nonZero, bright)
		}
	}

	// Verify resize target recreation works cleanly too.
	const w2, h2 = 320, 180
	buf2 := make([]byte, w2*h2*4)
	if !vizVulkanRenderForTest(gpu, &frame, ModeNeonBars, false, w2, h2, buf2) {
		t.Fatal("vizVulkanRenderForTest failed after resize")
	}
}
