package engine

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDeviceId(t *testing.T) {
	dir := t.TempDir()
	store := &fileStateStore{path: statePath(dir)}

	if err := ensureDeviceId(store); err != nil {
		t.Fatal(err)
	}
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.DeviceId) != 40 {
		t.Fatalf("device id %q is not 20 hex-encoded bytes", state.DeviceId)
	}

	// An existing ID is kept.
	first := state.DeviceId
	if err := ensureDeviceId(store); err != nil {
		t.Fatal(err)
	}
	if state, _ = store.Load(); state.DeviceId != first {
		t.Errorf("device id changed from %q to %q", first, state.DeviceId)
	}

	// Another installation gets another ID.
	other := &fileStateStore{path: statePath(t.TempDir())}
	if err := ensureDeviceId(other); err != nil {
		t.Fatal(err)
	}
	if state, _ = other.Load(); state.DeviceId == first {
		t.Errorf("two installations share device id %q", first)
	}
}

func TestStateFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	if err := ensureDeviceId(&fileStateStore{path: statePath(dir)}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("state file mode = %o, want 600", perm)
	}
}

func TestForgetCredentials(t *testing.T) {
	dir := t.TempDir()
	store := &fileStateStore{path: statePath(dir)}

	state, _ := store.Load()
	state.DeviceId = "device"
	state.Credentials.Username = "user"
	state.Credentials.Data = []byte("secret")
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}

	if err := ForgetCredentials(dir); err != nil {
		t.Fatal(err)
	}

	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Credentials.Username != "" || len(state.Credentials.Data) != 0 {
		t.Errorf("credentials kept: %+v", state.Credentials)
	}
	if state.DeviceId != "device" {
		t.Errorf("device id = %q, want it kept", state.DeviceId)
	}
}

func TestSendLatestDropsOldest(t *testing.T) {
	ch := make(chan int, 2)
	for i := 1; i <= 4; i++ {
		sendLatest(ch, i)
	}

	if a, b := <-ch, <-ch; a != 3 || b != 4 {
		t.Errorf("got %d, %d; want 3, 4", a, b)
	}
}

func TestRepeatModeOf(t *testing.T) {
	for _, tc := range []struct {
		track, context bool
		want           RepeatMode
	}{
		{false, false, RepeatOff},
		{true, false, RepeatTrack},
		{false, true, RepeatContext},
		// Spotify clients may set both; the track is what repeats.
		{true, true, RepeatTrack},
	} {
		if got := RepeatModeOf(tc.track, tc.context); got != tc.want {
			t.Errorf("RepeatModeOf(%v, %v) = %v, want %v", tc.track, tc.context, got, tc.want)
		}
	}
}

type panicStringer struct{}

func (panicStringer) String() string { panic("formatted a disabled log level") }

func TestLoggerSkipsDisabledLevels(t *testing.T) {
	var buf bytes.Buffer
	l := newLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))

	// Formatting panicStringer would panic if Trace/Debug did not check Enabled first.
	l.Tracef("%s", panicStringer{})
	l.Debugf("%s", panicStringer{})
	l.Trace(panicStringer{})
	l.Debug(panicStringer{})

	if buf.Len() != 0 {
		t.Errorf("unexpected output %q", buf.String())
	}
}

func TestDefaultAudioBackend(t *testing.T) {
	if got := defaultAudioBackend("windows"); got != "wasapi" {
		t.Errorf("windows backend = %q, want wasapi", got)
	}
	if got := defaultAudioBackend("darwin"); got != "audio-toolbox" {
		t.Errorf("darwin backend = %q, want audio-toolbox", got)
	}
	if got := defaultAudioBackend("linux"); got != "pulseaudio" {
		t.Errorf("linux backend = %q, want pulseaudio", got)
	}
}
