// Package visualizer provides a real-time 2048-point FFT psychoacoustic
// spectrum analyzer and hardware-accelerated GPU visualizer backends
// (Direct3D 12 / Vulkan / OpenGL on Windows, Vulkan / OpenGL on Linux, with a 60 FPS software
// fallback).
package visualizer

import "math"

const (
	FFTSize    = 2048
	BarCount   = 64
	WavePoints = 128
	SampleRate = 44100.0
)

// Mode selects the visual style rendered by the visualizer.
type Mode int32

const (
	ModeNeonBars Mode = iota
	ModeAuroraWave
	ModeEclipseRadial
)

// Frame holds one analyzed audio frame ready for GPU or CPU rendering.
type Frame struct {
	Bars       [BarCount]float32
	Peaks      [BarCount]float32
	Wave       [WavePoints]float32
	BeatEnergy float32
	Time       float32
}

// Analyzer transforms raw mono PCM windows into smooth, logarithmically spaced
// 64-band spectrum levels, floating peak-hold caps, waveform points, and a
// bass beat-energy metric with zero per-frame heap allocations.
type Analyzer struct {
	window   [FFTSize]float64
	re       [FFTSize]float64
	im       [FFTSize]float64
	binStart [BarCount]int
	binEnd   [BarCount]int
	tilt     [BarCount]float64

	bars      [BarCount]float64
	peaks     [BarCount]float64
	peakHold  [BarCount]int
	peakVel   [BarCount]float64
	wave      [WavePoints]float64
	agcPeak   float64
	beatSmooth float64
	lastPos   uint64
	staleCnt  int
	elapsed   float64
}

func NewAnalyzer() *Analyzer {
	a := &Analyzer{agcPeak: 0.35}

	// Precompute Hann window.
	for i := 0; i < FFTSize; i++ {
		a.window[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(FFTSize-1)))
	}

	// Map 64 perceptual logarithmic bands from 28 Hz to 18 kHz.
	const minFreq = 28.0
	const maxFreq = 18000.0
	logMin := math.Log10(minFreq)
	logMax := math.Log10(maxFreq)
	nyquistBins := FFTSize / 2

	for b := 0; b < BarCount; b++ {
		f0 := math.Pow(10, logMin+(logMax-logMin)*float64(b)/BarCount)
		f1 := math.Pow(10, logMin+(logMax-logMin)*float64(b+1)/BarCount)
		lo := int(math.Floor(f0 * FFTSize / SampleRate))
		hi := int(math.Ceil(f1 * FFTSize / SampleRate))
		if lo < 1 {
			lo = 1
		}
		if hi <= lo {
			hi = lo + 1
		}
		if hi >= nyquistBins {
			hi = nyquistBins - 1
		}
		if lo >= nyquistBins {
			lo = nyquistBins - 1
		}
		a.binStart[b] = lo
		a.binEnd[b] = hi

		// Gentle pink-noise perceptual tilt (+2.8 dB/octave) so highs sparkle
		// cleanly alongside strong sub-bass.
		center := math.Sqrt(f0 * f1)
		octaves := math.Log2(center / 250.0)
		a.tilt[b] = math.Pow(10, (octaves*2.4)/20.0)
	}

	return a
}

// Update ingests the latest FFTSize mono PCM samples (from AudioTap.Snapshot),
// computes the spectrum + waveform + beat energy, and returns a Frame ready for
// rendering. If active is false or audio has stalled (paused), bars decay
// smoothly to rest.
func (a *Analyzer) Update(pcm []float32, writePos uint64, dtSec float64, playing bool) Frame {
	if dtSec <= 0 || dtSec > 0.1 {
		dtSec = 1.0 / 60.0
	}
	a.elapsed += dtSec

	fresh := playing && writePos != 0 && writePos != a.lastPos
	if fresh {
		a.lastPos = writePos
		a.staleCnt = 0
	} else {
		a.staleCnt++
	}

	var targets [BarCount]float64
	var bassEnergy float64

	if playing && a.staleCnt < 8 && len(pcm) >= FFTSize {
		// Copy windowed samples into FFT buffer.
		for i := 0; i < FFTSize; i++ {
			a.re[i] = float64(pcm[i]) * a.window[i]
			a.im[i] = 0
		}
		fftRadix2(&a.re, &a.im)

		// Compute per-band RMS magnitude in dB.
		const invScale = 2.0 / float64(FFTSize)
		var frameMax float64
		var raw [BarCount]float64
		for b := 0; b < BarCount; b++ {
			lo, hi := a.binStart[b], a.binEnd[b]
			var sumSq float64
			count := 0
			for k := lo; k <= hi; k++ {
				mr := a.re[k] * invScale
				mi := a.im[k] * invScale
				sumSq += mr*mr + mi*mi
				count++
			}
			rms := 0.0
			if count > 0 {
				rms = math.Sqrt(sumSq/float64(count)) * a.tilt[b]
			}
			raw[b] = rms
			if rms > frameMax {
				frameMax = rms
			}
		}

		// Gentle AGC keeps both quiet acoustic and loud electronic tracks lively.
		if frameMax > a.agcPeak {
			a.agcPeak += (frameMax - a.agcPeak) * 0.18
		} else {
			a.agcPeak += (math.Max(frameMax, 0.08) - a.agcPeak) * 0.008
		}
		ref := math.Max(a.agcPeak, 0.06)

		for b := 0; b < BarCount; b++ {
			norm := raw[b] / ref
			// Logarithmic dB mapping (-48 dB floor .. 0 dB top) with slight S-curve.
			db := 20.0 * math.Log10(norm+1e-5)
			v := (db + 46.0) / 46.0
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			targets[b] = math.Pow(v, 1.15)
		}

		// Subtle 3-tap spatial smoothing so adjacent bars flow organically while
		// keeping sharp transients crisp.
		var smooth [BarCount]float64
		for b := 0; b < BarCount; b++ {
			l := targets[b]
			r := targets[b]
			if b > 0 {
				l = targets[b-1]
			}
			if b < BarCount-1 {
				r = targets[b+1]
			}
			smooth[b] = 0.2*l + 0.6*targets[b] + 0.2*r
		}
		targets = smooth

		// Bass beat energy (sub-bass & kick bands 0..9 ≈ 28..140 Hz).
		for b := 0; b < 10; b++ {
			bassEnergy += targets[b]
		}
		bassEnergy /= 10.0

		// Downsample most recent 1024 samples into 128 smoothed waveform points.
		waveStart := FFTSize - 1024
		const stride = 1024 / WavePoints
		for i := 0; i < WavePoints; i++ {
			var acc float64
			base := waveStart + i*stride
			for j := 0; j < stride; j++ {
				acc += float64(pcm[base+j])
			}
			sample := acc / float64(stride)
			a.wave[i] += (sample - a.wave[i]) * 0.45
		}
	} else {
		// Smoothly relax waveform toward zero when paused.
		for i := 0; i < WavePoints; i++ {
			a.wave[i] *= 0.85
		}
	}

	// Apply ballistic attack/release & peak-hold gravity per bar.
	var out Frame
	out.Time = float32(a.elapsed)

	for b := 0; b < BarCount; b++ {
		t := targets[b]
		if t > a.bars[b] {
			a.bars[b] += (t - a.bars[b]) * 0.52
		} else {
			a.bars[b] *= 0.86
			if a.bars[b] < 0.002 {
				a.bars[b] = 0
			}
		}

		if a.bars[b] >= a.peaks[b] {
			a.peaks[b] = a.bars[b]
			a.peakHold[b] = 14
			a.peakVel[b] = 0
		} else if a.peakHold[b] > 0 {
			a.peakHold[b]--
		} else {
			a.peakVel[b] += 0.0024
			a.peaks[b] -= a.peakVel[b]
			if a.peaks[b] < a.bars[b] {
				a.peaks[b] = a.bars[b]
				a.peakVel[b] = 0
			}
		}

		out.Bars[b] = float32(a.bars[b])
		out.Peaks[b] = float32(a.peaks[b])
	}

	if bassEnergy > a.beatSmooth {
		a.beatSmooth += (bassEnergy - a.beatSmooth) * 0.45
	} else {
		a.beatSmooth += (bassEnergy - a.beatSmooth) * 0.12
	}
	out.BeatEnergy = float32(a.beatSmooth)

	for i := 0; i < WavePoints; i++ {
		out.Wave[i] = float32(a.wave[i])
	}

	return out
}

// fftRadix2 computes an in-place iterative Cooley-Tukey radix-2 FFT.
func fftRadix2(re, im *[FFTSize]float64) {
	// Bit-reversal permutation.
	for i, j := 1, 0; i < FFTSize; i++ {
		bit := FFTSize >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}

	for length := 2; length <= FFTSize; length <<= 1 {
		half := length >> 1
		ang := -2.0 * math.Pi / float64(length)
		wLenRe := math.Cos(ang)
		wLenIm := math.Sin(ang)

		for i := 0; i < FFTSize; i += length {
			wRe, wIm := 1.0, 0.0
			for j := 0; j < half; j++ {
				uRe := re[i+j]
				uIm := im[i+j]
				k := i + j + half
				vRe := re[k]*wRe - im[k]*wIm
				vIm := re[k]*wIm + im[k]*wRe
				re[i+j] = uRe + vRe
				im[i+j] = uIm + vIm
				re[k] = uRe - vRe
				im[k] = uIm - vIm

				nextWRe := wRe*wLenRe - wIm*wLenIm
				wIm = wRe*wLenIm + wIm*wLenRe
				wRe = nextWRe
			}
		}
	}
}
