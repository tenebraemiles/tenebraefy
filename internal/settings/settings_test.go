package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsWithoutFile(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != DefaultBitrate {
		t.Errorf("bitrate = %d, want %d", s.Bitrate, DefaultBitrate)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	wantFont := "Fira Sans,16,-1,5,400,0,0,0,0,0,0,0,0,0,0,1"
	if err := Save(dir, Settings{Bitrate: 96, MinimizeToTray: true, LyricsFont: wantFont, BrowseGridView: true}); err != nil {
		t.Fatal(err)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != 96 || !s.MinimizeToTray || s.LyricsFont != wantFont || !s.BrowseGridView {
		t.Errorf("loaded %+v, want bitrate 96, minimize to tray, lyrics font %q, and browse grid view", s, wantFont)
	}
}

func TestLoadReplacesUnknownBitrate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"bitrate": 1411}`), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != DefaultBitrate {
		t.Errorf("bitrate = %d, want the default %d", s.Bitrate, DefaultBitrate)
	}
}

func TestLoadClampsCrossfadeAndLyricsOffset(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"),
		[]byte(`{"bitrate": 320, "crossfade_ms": 99999, "lyrics_offset_ms": -9999}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.CrossfadeMs != MaxCrossfadeMs {
		t.Errorf("crossfade_ms = %d, want %d", s.CrossfadeMs, MaxCrossfadeMs)
	}
	if s.LyricsOffsetMs != MinLyricsOffsetMs {
		t.Errorf("lyrics_offset_ms = %d, want %d", s.LyricsOffsetMs, MinLyricsOffsetMs)
	}
}
