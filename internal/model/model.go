// Package model holds the plain data types shared by the engine, the Web API
// client and the UI.
package model

import "strings"

type Track struct {
	URI         string
	Name        string
	Artists     []string
	ArtistURIs  []string
	Album       string
	AlbumURI    string
	DurationMs  int
	CoverURL    string
	TrackNumber int
	Explicit    bool
}

func (t Track) ArtistNames() string {
	return strings.Join(t.Artists, ", ")
}

type Album struct {
	URI         string
	Name        string
	Artists     []string
	ArtistURIs  []string
	ReleaseDate string
	AlbumType   string
	TotalTracks int
	CoverURL    string
}

func (a Album) ArtistNames() string {
	return strings.Join(a.Artists, ", ")
}

type AlbumDetail struct {
	Album
	Tracks []Track
}

type Artist struct {
	URI       string
	Name      string
	Followers int
	Genres    []string
	ImageURL  string
}

type ArtistDetail struct {
	Artist
	TopTracks []Track
	Albums    []Album
}

type Playlist struct {
	URI         string
	Name        string
	Description string
	Owner       string
	OwnerID     string
	Length      int
	CoverURL    string
}

type SearchResults struct {
	Tracks    []Track
	Albums    []Album
	Artists   []Artist
	Playlists []Playlist
}

type HomeData struct {
	RecentlyPlayed []Track
	TopTracks      []Track
	TopArtists     []Artist
}

type Device struct {
	ID            string
	Name          string
	Type          string
	IsActive      bool
	IsRestricted  bool
	VolumePercent int
}

// PlayQueue is what plays from the current track on, in play order.
type PlayQueue struct {
	ContextURI  string
	ContextName string
	Shuffle     bool

	// Current is nil when nothing is playing.
	Current *Track
	// Queued holds the tracks queued by the user, which play first.
	Queued []Track
	// Next holds the rest of the context, as far as it is loaded.
	Next []Track
	// Complete is false when more of the context follows Next.
	Complete bool
}

// PlaybackSession holds the last playback state and Playing Now snapshot so
// Tenebraefy can restore where the user left off (paused) on restart.
type PlaybackSession struct {
	ContextURI    string
	Track         Track
	PositionMs    int64
	Shuffle       bool
	RepeatTrack   bool
	RepeatContext bool
	QueuedURIs    []string
	Queue         *PlayQueue
}

// Lyrics are the lyrics of a track.
type Lyrics struct {
	// Synced reports whether every line carries the time it is sung at.
	Synced bool
	Lines  []LyricsLine
	// Provider names who supplied the lyrics, for crediting them.
	Provider string
}

type LyricsLine struct {
	// StartMs is when the line is sung, zero when the lyrics are not synced.
	StartMs int64
	Text    string
}

// SpotifyID extracts the base62 ID from a Spotify URI like "spotify:track:abc".
func SpotifyID(uri string) string {
	idx := strings.LastIndexByte(uri, ':')
	if idx < 0 || idx+1 >= len(uri) {
		return ""
	}
	return uri[idx+1:]
}

// SpotifyWebURL converts a Spotify URI like "spotify:track:abc" to an
// open.spotify.com URL, or empty if the URI is not a standard entity URI.
func SpotifyWebURL(uri string) string {
	parts := strings.Split(uri, ":")
	if len(parts) == 3 && parts[0] == "spotify" && parts[1] != "" && parts[2] != "" {
		return "https://open.spotify.com/" + parts[1] + "/" + parts[2]
	}
	return ""
}
