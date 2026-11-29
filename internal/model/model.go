// Package model holds the plain data types shared by the engine, the Web API
// client and the UI.
package model

import "strings"

type Track struct {
	URI        string
	Name       string
	Artists    []string
	Album      string
	DurationMs int
	CoverURL   string
}

func (t Track) ArtistNames() string {
	return strings.Join(t.Artists, ", ")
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

type Playlist struct {
	URI    string
	Name   string
	Owner  string
	Length int
}
