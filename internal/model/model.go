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

type Playlist struct {
	URI    string
	Name   string
	Owner  string
	Length int
}
