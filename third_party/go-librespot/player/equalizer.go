package player

import (
	"math"
	"sync/atomic"
)

// EqualizerBandCount is the number of ISO octave bands in the graphic/parametric
// equalizer (32 Hz through 16 kHz).
const EqualizerBandCount = 10

// EqualizerMinDB and EqualizerMaxDB clamp preamp and band gain values.
const (
	EqualizerMinDB = -12.0
	EqualizerMaxDB = 12.0
)

// EqualizerBandFreqs lists the center/corner frequency (Hz) of each band.
var EqualizerBandFreqs = [EqualizerBandCount]float64{
	32, 64, 125, 250, 500, 1000, 2000, 4000, 8000, 16000,
}

// EqualizerConfig describes the user's equalizer state.
type EqualizerConfig struct {
	Enabled bool
	Preamp  float64                     // dB, [-12, +12]
	Bands   [EqualizerBandCount]float64 // dB, [-12, +12]
}

// Clamp returns a copy of cfg with preamp and band gains clamped to safe bounds.
func (cfg EqualizerConfig) Clamp() EqualizerConfig {
	cfg.Preamp = clampEQDB(cfg.Preamp)
	for i := range cfg.Bands {
		cfg.Bands[i] = clampEQDB(cfg.Bands[i])
	}
	return cfg
}

func clampEQDB(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < EqualizerMinDB {
		return EqualizerMinDB
	}
	if v > EqualizerMaxDB {
		return EqualizerMaxDB
	}
	return v
}

type biquadCoeffs struct {
	active bool
	b0, b1, b2 float64
	a1, a2     float64
}

type eqCoeffs struct {
	active bool
	preamp float64
	bands  [EqualizerBandCount]biquadCoeffs
}

type biquadState struct {
	z1, z2 float64
}

// Equalizer is a real-time, lock-free 10-band stereo biquad equalizer running
// in float64 precision (Direct Form II Transposed) with soft-knee output
// limiting to prevent digital clipping when boosting bass or treble.
//
// Configure may be called from any goroutine at any time without blocking the
// audio output thread. Process is called exclusively from the audio output
// reader goroutine.
type Equalizer struct {
	sampleRate   float64
	coeffs       atomic.Pointer[eqCoeffs]
	resetPending atomic.Bool

	// Per-band, per-channel filter delay lines (audio thread only).
	state    [EqualizerBandCount][Channels]biquadState
	wasActive bool
}

// NewEqualizer creates a stereo equalizer for SampleRate initialized with cfg.
func NewEqualizer(cfg EqualizerConfig) *Equalizer {
	eq := &Equalizer{sampleRate: SampleRate}
	eq.Configure(cfg)
	return eq
}

// Configure updates the equalizer parameters immediately and lock-free.
func (eq *Equalizer) Configure(cfg EqualizerConfig) {
	if eq == nil {
		return
	}
	eq.coeffs.Store(computeEQCoeffs(cfg.Clamp(), eq.sampleRate))
}

// Reset schedules the filter delay lines to be cleared before the next audio
// buffer is processed (e.g., on seek). Safe from any goroutine.
func (eq *Equalizer) Reset() {
	if eq == nil {
		return
	}
	eq.resetPending.Store(true)
}

func (eq *Equalizer) clearState() {
	for b := range eq.state {
		for c := range eq.state[b] {
			eq.state[b][c] = biquadState{}
		}
	}
}

// Process applies the equalizer in-place to interleaved stereo float32 samples.
func (eq *Equalizer) Process(samples []float32) {
	if eq == nil || len(samples) == 0 {
		return
	}
	if eq.resetPending.Swap(false) {
		eq.clearState()
	}

	c := eq.coeffs.Load()
	if c == nil || !c.active {
		if eq.wasActive {
			eq.clearState()
			eq.wasActive = false
		}
		return
	}
	eq.wasActive = true

	preamp := c.preamp
	frames := len(samples) - (len(samples) % Channels)

	for i := 0; i < frames; i += Channels {
		for ch := 0; ch < Channels; ch++ {
			x := float64(samples[i+ch]) * preamp
			for b := 0; b < EqualizerBandCount; b++ {
				bc := &c.bands[b]
				if !bc.active {
					continue
				}
				st := &eq.state[b][ch]
				y := bc.b0*x + st.z1
				st.z1 = bc.b1*x - bc.a1*y + st.z2
				st.z2 = bc.b2*x - bc.a2*y
				x = y
			}
			// Transparent soft-knee limiter above 0.95 prevents harsh digital
			// clipping when heavy bass/treble boosts push loud masters over 0 dBFS.
			if x > 0.95 {
				x = 0.95 + 0.0499*math.Tanh((x-0.95)/0.05)
			} else if x < -0.95 {
				x = -0.95 + 0.0499*math.Tanh((x+0.95)/0.05)
			}
			out := float32(x)
			if out > maxSampleValue {
				out = maxSampleValue
			} else if out < -1 {
				out = -1
			}
			samples[i+ch] = out
		}
	}

	// Flush denormals once per buffer to prevent CPU spikes during silence.
	for b := 0; b < EqualizerBandCount; b++ {
		if !c.bands[b].active {
			continue
		}
		for ch := 0; ch < Channels; ch++ {
			st := &eq.state[b][ch]
			if math.Abs(st.z1) < 1e-25 {
				st.z1 = 0
			}
			if math.Abs(st.z2) < 1e-25 {
				st.z2 = 0
			}
		}
	}
}

// ResponseDB computes the exact analytical magnitude response (in dB) of cfg
// at freqHz for SampleRate, suitable for rendering a real-time EQ curve.
func (cfg EqualizerConfig) ResponseDB(freqHz float64) float64 {
	c := computeEQCoeffs(cfg.Clamp(), SampleRate)
	if !c.active {
		return 0
	}
	w := 2 * math.Pi * freqHz / SampleRate
	cosW := math.Cos(w)
	cos2W := math.Cos(2 * w)
	sinW := math.Sin(w)
	sin2W := math.Sin(2 * w)

	magSq := c.preamp * c.preamp
	for b := 0; b < EqualizerBandCount; b++ {
		bc := &c.bands[b]
		if !bc.active {
			continue
		}
		numRe := bc.b0 + bc.b1*cosW + bc.b2*cos2W
		numIm := -(bc.b1*sinW + bc.b2*sin2W)
		denRe := 1 + bc.a1*cosW + bc.a2*cos2W
		denIm := -(bc.a1*sinW + bc.a2*sin2W)
		den := denRe*denRe + denIm*denIm
		if den > 0 {
			magSq *= (numRe*numRe + numIm*numIm) / den
		}
	}
	if magSq <= 1e-12 {
		return -60
	}
	return 10 * math.Log10(magSq)
}

func computeEQCoeffs(cfg EqualizerConfig, sampleRate float64) *eqCoeffs {
	c := &eqCoeffs{
		preamp: math.Pow(10, cfg.Preamp/20.0),
	}
	if !cfg.Enabled {
		return c
	}

	anyActive := math.Abs(cfg.Preamp) >= 0.01
	for i, freq := range EqualizerBandFreqs {
		gainDB := cfg.Bands[i]
		if math.Abs(gainDB) < 0.01 {
			continue
		}
		anyActive = true
		switch i {
		case 0:
			c.bands[i] = lowShelfBiquad(freq, sampleRate, gainDB, 1.0)
		case EqualizerBandCount - 1:
			c.bands[i] = highShelfBiquad(freq, sampleRate, gainDB, 1.0)
		default:
			// Q = sqrt(2) gives a smooth 1-octave bandwidth matching the ISO
			// octave band spacing without dips or excessive overlap.
			c.bands[i] = peakingBiquad(freq, sampleRate, gainDB, math.Sqrt2)
		}
	}
	c.active = anyActive
	return c
}

// peakingBiquad computes normalized Robert Bristow-Johnson peaking EQ biquad coefficients.
func peakingBiquad(freq, sampleRate, gainDB, q float64) biquadCoeffs {
	a := math.Pow(10, gainDB/40.0)
	w0 := 2 * math.Pi * freq / sampleRate
	cosW0 := math.Cos(w0)
	sinW0 := math.Sin(w0)
	alpha := sinW0 / (2 * q)

	b0 := 1 + alpha*a
	b1 := -2 * cosW0
	b2 := 1 - alpha*a
	a0 := 1 + alpha/a
	a1 := -2 * cosW0
	a2 := 1 - alpha/a

	return biquadCoeffs{
		active: true,
		b0:     b0 / a0,
		b1:     b1 / a0,
		b2:     b2 / a0,
		a1:     a1 / a0,
		a2:     a2 / a0,
	}
}

// lowShelfBiquad computes normalized Robert Bristow-Johnson low-shelf biquad coefficients.
func lowShelfBiquad(freq, sampleRate, gainDB, slope float64) biquadCoeffs {
	a := math.Pow(10, gainDB/40.0)
	w0 := 2 * math.Pi * freq / sampleRate
	cosW0 := math.Cos(w0)
	sinW0 := math.Sin(w0)
	alpha := (sinW0 / 2) * math.Sqrt((a+1/a)*(1/slope-1)+2)
	twoSqrtAAlpha := 2 * math.Sqrt(a) * alpha

	b0 := a * ((a + 1) - (a-1)*cosW0 + twoSqrtAAlpha)
	b1 := 2 * a * ((a - 1) - (a+1)*cosW0)
	b2 := a * ((a + 1) - (a-1)*cosW0 - twoSqrtAAlpha)
	a0 := (a + 1) + (a-1)*cosW0 + twoSqrtAAlpha
	a1 := -2 * ((a - 1) + (a+1)*cosW0)
	a2 := (a + 1) + (a-1)*cosW0 - twoSqrtAAlpha

	return biquadCoeffs{
		active: true,
		b0:     b0 / a0,
		b1:     b1 / a0,
		b2:     b2 / a0,
		a1:     a1 / a0,
		a2:     a2 / a0,
	}
}

// highShelfBiquad computes normalized Robert Bristow-Johnson high-shelf biquad coefficients.
func highShelfBiquad(freq, sampleRate, gainDB, slope float64) biquadCoeffs {
	a := math.Pow(10, gainDB/40.0)
	w0 := 2 * math.Pi * freq / sampleRate
	cosW0 := math.Cos(w0)
	sinW0 := math.Sin(w0)
	alpha := (sinW0 / 2) * math.Sqrt((a+1/a)*(1/slope-1)+2)
	twoSqrtAAlpha := 2 * math.Sqrt(a) * alpha

	b0 := a * ((a + 1) + (a-1)*cosW0 + twoSqrtAAlpha)
	b1 := -2 * a * ((a - 1) + (a+1)*cosW0)
	b2 := a * ((a + 1) + (a-1)*cosW0 - twoSqrtAAlpha)
	a0 := (a + 1) - (a-1)*cosW0 + twoSqrtAAlpha
	a1 := 2 * ((a - 1) - (a+1)*cosW0)
	a2 := (a + 1) - (a-1)*cosW0 - twoSqrtAAlpha

	return biquadCoeffs{
		active: true,
		b0:     b0 / a0,
		b1:     b1 / a0,
		b2:     b2 / a0,
		a1:     a1 / a0,
		a2:     a2 / a0,
	}
}
