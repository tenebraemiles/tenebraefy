package visualizer

import (
	"math"
	"testing"
)

func TestAnalyzerDetectsSpectrumAndWave(t *testing.T) {
	a := NewAnalyzer()
	pcm := make([]float32, FFTSize)
	for i := range pcm {
		sec := float64(i) / SampleRate
		pcm[i] = float32(0.45*math.Sin(2*math.Pi*80*sec) + 0.35*math.Sin(2*math.Pi*1000*sec))
	}

	var frame Frame
	for step := uint64(1); step <= 10; step++ {
		frame = a.Update(pcm, step*1024, 1.0/60.0, true)
	}

	var maxBar, maxPeak, maxWave float32
	for _, b := range frame.Bars {
		if b > maxBar {
			maxBar = b
		}
	}
	for _, p := range frame.Peaks {
		if p > maxPeak {
			maxPeak = p
		}
	}
	for _, w := range frame.Wave {
		if w < 0 {
			w = -w
		}
		if w > maxWave {
			maxWave = w
		}
	}
	if maxBar < 0.4 {
		t.Fatalf("expected strong spectrum bars for 80Hz+1kHz signal, got maxBar=%f", maxBar)
	}
	if maxPeak < 0.4 {
		t.Fatalf("expected peak-hold caps >= 0.4, got maxPeak=%f", maxPeak)
	}
	if maxWave < 0.2 {
		t.Fatalf("expected non-zero waveform points, got maxWave=%f", maxWave)
	}
	if frame.BeatEnergy <= 0 {
		t.Fatalf("expected positive bass beat energy, got %f", frame.BeatEnergy)
	}
}
