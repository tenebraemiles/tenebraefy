// Package library caches the user's playlists and their tracks on disk, so
// that they show at once on the next start and while Spotify is slow.
package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/tenebraemiles/tenebraefy/internal/fsutil"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// version is bumped when the file format changes; files of another version
// are ignored.
const version = 1

// Store keeps one cache per account under its directory.
type Store struct {
	dir        string
	recentMu   sync.Mutex
	playbackMu sync.Mutex
}

func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

type playlistsFile struct {
	Version   int
	Playlists []model.Playlist
}

type tracksFile struct {
	Version int
	URI     string
	Tracks  []model.Track
}

type profileFile struct {
	Version     int
	DisplayName string
	ImageURL    string
}

type recentFile struct {
	Version int
	Tracks  []model.Track
}

type playbackFile struct {
	Version int
	Session model.PlaybackSession
}

const maxRecentTracks = 50

// userDir is the cache of one account. Usernames are plain identifiers, but
// one from a corrupted file must not escape the store or use invalid Windows
// path characters / reserved device names.
func (s *Store) userDir(user string) (string, error) {
	if user == "" || user == "." || user == ".." ||
		strings.Contains(user, "..") ||
		strings.ContainsAny(user, `/\:*?"<>|`) ||
		strings.HasSuffix(user, ".") || strings.HasSuffix(user, " ") {
		return "", fmt.Errorf("invalid username %q", user)
	}
	for _, r := range user {
		if r < 0x20 {
			return "", fmt.Errorf("invalid username %q", user)
		}
	}
	upper := strings.ToUpper(user)
	if base, _, ok := strings.Cut(upper, "."); ok {
		upper = base
	}
	switch upper {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "", fmt.Errorf("invalid username %q", user)
	}
	return filepath.Join(s.dir, user), nil
}

// LastUser is the account whose library was saved last, empty if none.
func (s *Store) LastUser() string {
	data, err := os.ReadFile(filepath.Join(s.dir, "user"))
	if err != nil {
		return ""
	}
	user := strings.TrimSpace(string(data))
	if _, err := s.userDir(user); err != nil {
		return ""
	}
	return user
}

// SetLastUser records the account to show the library of on the next start;
// empty forgets it, for one who logged out.
func (s *Store) SetLastUser(user string) error {
	path := filepath.Join(s.dir, "user")
	if user == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if _, err := s.userDir(user); err != nil {
		return err
	}
	return writeFile(path, []byte(user+"\n"))
}

// Playlists returns the saved playlists of user, and whether there were any.
func (s *Store) Playlists(user string) ([]model.Playlist, bool) {
	dir, err := s.userDir(user)
	if err != nil {
		return nil, false
	}
	var f playlistsFile
	if !readJSON(filepath.Join(dir, "playlists.json"), &f) || f.Version != version {
		return nil, false
	}
	return f.Playlists, true
}

func (s *Store) SavePlaylists(user string, playlists []model.Playlist) error {
	dir, err := s.userDir(user)
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "playlists.json"), playlistsFile{Version: version, Playlists: playlists})
}

// tracksPath names the file of a context by a hash of its URI, which may
// hold characters unfit for a file name.
func tracksPath(dir, uri string) string {
	sum := sha256.Sum256([]byte(uri))
	return filepath.Join(dir, "tracks", hex.EncodeToString(sum[:16])+".json")
}

// Tracks returns the saved tracks of the context uri, and whether there were
// any saved.
func (s *Store) Tracks(user, uri string) ([]model.Track, bool) {
	dir, err := s.userDir(user)
	if err != nil {
		return nil, false
	}
	var f tracksFile
	if !readJSON(tracksPath(dir, uri), &f) || f.Version != version || f.URI != uri {
		return nil, false
	}
	return f.Tracks, true
}

func (s *Store) SaveTracks(user, uri string, tracks []model.Track) error {
	dir, err := s.userDir(user)
	if err != nil {
		return err
	}
	return writeJSON(tracksPath(dir, uri), tracksFile{Version: version, URI: uri, Tracks: tracks})
}

// Profile returns the cached display name and avatar image bytes of user.
func (s *Store) Profile(user string) (displayName string, avatar []byte, ok bool) {
	dir, err := s.userDir(user)
	if err != nil {
		return "", nil, false
	}
	var f profileFile
	if !readJSON(filepath.Join(dir, "profile.json"), &f) || f.Version != version {
		return "", nil, false
	}
	img, _ := os.ReadFile(filepath.Join(dir, "avatar.img"))
	return f.DisplayName, img, true
}

// SaveProfile persists the user's display name and avatar bytes on disk so
// the profile picture shows immediately on the next start.
func (s *Store) SaveProfile(user, displayName, imageURL string, avatar []byte) error {
	dir, err := s.userDir(user)
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "profile.json"), profileFile{
		Version:     version,
		DisplayName: displayName,
		ImageURL:    imageURL,
	}); err != nil {
		return err
	}
	avatarPath := filepath.Join(dir, "avatar.img")
	if len(avatar) > 0 {
		return writeFile(avatarPath, avatar)
	}
	if err := os.Remove(avatarPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// RecentTracks returns the user's locally recorded recently played tracks,
// most recent first.
func (s *Store) RecentTracks(user string) []model.Track {
	s.recentMu.Lock()
	defer s.recentMu.Unlock()

	dir, err := s.userDir(user)
	if err != nil {
		return nil
	}
	var f recentFile
	if !readJSON(filepath.Join(dir, "recent.json"), &f) || f.Version != version {
		return nil
	}
	return f.Tracks
}

// RecordRecentTrack prepends track to the user's recently played history,
// deduplicating by URI and capping the history to maxRecentTracks.
func (s *Store) RecordRecentTrack(user string, track model.Track) error {
	if track.URI == "" {
		return nil
	}
	s.recentMu.Lock()
	defer s.recentMu.Unlock()

	dir, err := s.userDir(user)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "recent.json")

	var f recentFile
	var existing []model.Track
	if readJSON(path, &f) && f.Version == version {
		existing = f.Tracks
	}
	if len(existing) > 0 && existing[0].URI == track.URI && existing[0].Name == track.Name {
		return nil
	}

	next := make([]model.Track, 0, min(len(existing)+1, maxRecentTracks))
	next = append(next, track)
	for _, t := range existing {
		if t.URI == track.URI {
			continue
		}
		next = append(next, t)
		if len(next) >= maxRecentTracks {
			break
		}
	}
	return writeJSON(path, recentFile{Version: version, Tracks: next})
}

// PlaybackSession returns the saved playback session of user, if any.
func (s *Store) PlaybackSession(user string) (model.PlaybackSession, bool) {
	s.playbackMu.Lock()
	defer s.playbackMu.Unlock()

	dir, err := s.userDir(user)
	if err != nil {
		return model.PlaybackSession{}, false
	}
	var f playbackFile
	if !readJSON(filepath.Join(dir, "playback.json"), &f) || f.Version != version || f.Session.Track.URI == "" {
		return model.PlaybackSession{}, false
	}
	return f.Session, true
}

// SavePlaybackSession persists user's current track, position, options, and
// Playing Now queue so it can be restored paused on the next start.
func (s *Store) SavePlaybackSession(user string, sess model.PlaybackSession) error {
	if sess.Track.URI == "" {
		return nil
	}
	s.playbackMu.Lock()
	defer s.playbackMu.Unlock()

	dir, err := s.userDir(user)
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "playback.json"), playbackFile{Version: version, Session: sess})
}

// readJSON decodes path into v, reporting whether it existed and parsed.
func readJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(path, data)
}

// writeFile replaces path atomically, so that a crash never leaves half a
// file behind. The library reveals what the user listens to, so it is kept
// private.
func writeFile(path string, data []byte) error {
	return fsutil.WriteFileAtomic(path, data)
}

// Added returns the tracks of after that before did not have, in order.
func Added(before, after []model.Track) []model.Track {
	known := make(map[string]struct{}, len(before))
	for _, t := range before {
		known[t.URI] = struct{}{}
	}
	var added []model.Track
	for _, t := range after {
		if _, ok := known[t.URI]; !ok {
			added = append(added, t)
		}
	}
	return added
}

// SameTracks reports whether a and b list the same tracks in the same order
// with the same details.
func SameTracks(a, b []model.Track) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].URI != b[i].URI || a[i].Name != b[i].Name || a[i].Album != b[i].Album ||
			a[i].DurationMs != b[i].DurationMs || a[i].CoverURL != b[i].CoverURL ||
			!slices.Equal(a[i].Artists, b[i].Artists) {
			return false
		}
	}
	return true
}
