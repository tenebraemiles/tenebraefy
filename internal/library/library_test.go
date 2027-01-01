package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

func track(uri string) model.Track {
	return model.Track{URI: uri, Name: "Song " + uri, Artists: []string{"Artist"}, DurationMs: 1000}
}

func TestPlaylistsRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, ok := s.Playlists("user1"); ok {
		t.Fatal("empty store has playlists")
	}

	want := []model.Playlist{{URI: "spotify:playlist:a", Name: "A", Length: 3}}
	if err := s.SavePlaylists("user1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Playlists("user1")
	if !ok || len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %+v, %v; want %+v", got, ok, want)
	}
	if _, ok := s.Playlists("user2"); ok {
		t.Error("another account sees user1's playlists")
	}
}

func TestTracksRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	const uri = "spotify:user:user1:collection"
	want := []model.Track{track("spotify:track:1"), track("spotify:track:2")}
	if err := s.SaveTracks("user1", uri, want); err != nil {
		t.Fatal(err)
	}

	got, ok := s.Tracks("user1", uri)
	if !ok || !SameTracks(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, ok, want)
	}
	if _, ok := s.Tracks("user1", "spotify:playlist:other"); ok {
		t.Error("tracks of another context returned")
	}

	// An empty listing is saved as such, not as missing.
	if err := s.SaveTracks("user1", uri, nil); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Tracks("user1", uri); !ok || len(got) != 0 {
		t.Errorf("empty listing read as %+v, %v", got, ok)
	}
}

func TestLastUser(t *testing.T) {
	s := NewStore(t.TempDir())
	if s.LastUser() != "" {
		t.Fatal("empty store has a last user")
	}
	if err := s.SetLastUser("user1"); err != nil {
		t.Fatal(err)
	}
	if got := s.LastUser(); got != "user1" {
		t.Errorf("last user = %q", got)
	}
	if err := s.SetLastUser(""); err != nil {
		t.Fatal(err)
	}
	if got := s.LastUser(); got != "" {
		t.Errorf("last user after forgetting = %q", got)
	}
}

func TestRejectsPathsInUsernames(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "library"))
	for _, user := range []string{
		"../escape", "a/b", `a\b`, "..", ".", "",
		"C:drive", "bad*name", "CON", "nul.txt", "COM1", "trailing.", "trailing ", "ctrl\x00char",
	} {
		if err := s.SavePlaylists(user, nil); err == nil {
			t.Errorf("saved playlists for username %q", user)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "escape")); err == nil {
		t.Error("a file was written outside the store")
	}
}

func TestOtherVersionsAreIgnored(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := os.MkdirAll(filepath.Join(dir, "user1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "user1", "playlists.json"), []byte(`{"Version": 99, "Playlists": [{"URI": "x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Playlists("user1"); ok {
		t.Error("a file of another version was used")
	}
}

func TestFilesArePrivate(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.SavePlaylists("user1", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "user1", "playlists.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("mode = %o, want 600", perm)
	}
}

func TestAdded(t *testing.T) {
	before := []model.Track{track("1"), track("2")}
	after := []model.Track{track("3"), track("1"), track("2"), track("4")}
	added := Added(before, after)
	if len(added) != 2 || added[0].URI != "3" || added[1].URI != "4" {
		t.Errorf("added = %+v", added)
	}
}

func TestProfileRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, _, ok := s.Profile("user1"); ok {
		t.Fatal("empty store has profile")
	}
	if err := s.SaveProfile("user1", "Display Name", "https://i.scdn.co/image/abc", []byte("jpegdata")); err != nil {
		t.Fatal(err)
	}
	name, img, ok := s.Profile("user1")
	if !ok || name != "Display Name" || string(img) != "jpegdata" {
		t.Errorf("Profile = (%q, %q, %v)", name, string(img), ok)
	}
}

func TestRecentTracksRoundTripAndDedup(t *testing.T) {
	s := NewStore(t.TempDir())
	if got := s.RecentTracks("user1"); len(got) != 0 {
		t.Fatalf("empty store has recent tracks: %+v", got)
	}

	if err := s.RecordRecentTrack("user1", track("spotify:track:1")); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRecentTrack("user1", track("spotify:track:2")); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRecentTrack("user1", track("spotify:track:1")); err != nil {
		t.Fatal(err)
	}

	got := s.RecentTracks("user1")
	if len(got) != 2 || got[0].URI != "spotify:track:1" || got[1].URI != "spotify:track:2" {
		t.Errorf("RecentTracks = %+v, want [1, 2]", got)
	}
}

func TestPlaybackSessionRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, ok := s.PlaybackSession("user1"); ok {
		t.Fatal("empty store has playback session")
	}

	cur := track("spotify:track:cur")
	want := model.PlaybackSession{
		ContextURI:    "spotify:playlist:abc",
		Track:         cur,
		PositionMs:    42500,
		Shuffle:       true,
		RepeatContext: true,
		QueuedURIs:    []string{"spotify:track:q1", "spotify:track:q2"},
		Queue: &model.PlayQueue{
			ContextURI: "spotify:playlist:abc",
			Shuffle:    true,
			Current:    &cur,
			Queued:     []model.Track{track("spotify:track:q1"), track("spotify:track:q2")},
			Next:       []model.Track{track("spotify:track:next1")},
		},
	}
	if err := s.SavePlaybackSession("user1", want); err != nil {
		t.Fatal(err)
	}

	got, ok := s.PlaybackSession("user1")
	if !ok {
		t.Fatal("saved playback session not found")
	}
	if got.ContextURI != want.ContextURI || got.Track.URI != want.Track.URI ||
		got.PositionMs != want.PositionMs || !got.Shuffle || !got.RepeatContext ||
		len(got.QueuedURIs) != 2 || got.Queue == nil || got.Queue.Current == nil ||
		got.Queue.Current.URI != cur.URI || len(got.Queue.Next) != 1 {
		t.Errorf("PlaybackSession = %+v, want %+v", got, want)
	}
}
