package player

import "sync/atomic"

// AudioTapSize is the number of mono frames held in the lock-free visualizer
// ring buffer (4096 frames ≈ 93 ms at 44.1 kHz, power of two for fast masking).
const AudioTapSize = 4096

const audioTapMask = AudioTapSize - 1

// AudioTap is a zero-allocation, lock-free single-producer/single-consumer PCM
// ring buffer tapped right after the equalizer on the audio output thread.
// When inactive (visualizer hidden), Write returns immediately with a single
// atomic load and zero overhead.
type AudioTap struct {
	active atomic.Bool
	// writePos monotonically counts written mono frames.
	writePos atomic.Uint64
	// ring stores mono mixdown samples (L+R)*0.5.
	ring [AudioTapSize]float32
}

// NewAudioTap creates an inactive PCM audio tap.
func NewAudioTap() *AudioTap {
	return &AudioTap{}
}

// SetActive enables or disables sample capture. Safe from any goroutine.
func (t *AudioTap) SetActive(on bool) {
	if t == nil {
		return
	}
	t.active.Store(on)
}

// Write records interleaved stereo float32 samples into the ring buffer.
// Called exclusively on the audio output thread; never allocates or locks.
func (t *AudioTap) Write(samples []float32) {
	if t == nil || !t.active.Load() || len(samples) < Channels {
		return
	}
	pos := t.writePos.Load()
	frames := len(samples) / Channels
	for i := 0; i < frames; i++ {
		l := samples[i*Channels]
		r := samples[i*Channels+1]
		t.ring[pos&audioTapMask] = (l + r) * 0.5
		pos++
	}
	t.writePos.Store(pos)
}

// Snapshot copies the most recent len(dst) mono samples into dst (oldest to
// newest) and returns the monotonic write position so callers can detect
// whether fresh audio has arrived since the previous frame.
func (t *AudioTap) Snapshot(dst []float32) uint64 {
	if t == nil || len(dst) == 0 {
		return 0
	}
	n := len(dst)
	if n > AudioTapSize {
		n = AudioTapSize
	}
	pos := t.writePos.Load()
	if pos == 0 {
		clear(dst)
		return 0
	}
	start := pos - uint64(n)
	if pos < uint64(n) {
		pad := n - int(pos)
		clear(dst[:pad])
		for i := 0; i < int(pos); i++ {
			dst[pad+i] = t.ring[uint64(i)&audioTapMask]
		}
		return pos
	}
	for i := 0; i < n; i++ {
		dst[i] = t.ring[(start+uint64(i))&audioTapMask]
	}
	return pos
}
