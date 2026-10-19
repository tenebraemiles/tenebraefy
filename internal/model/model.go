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

type Playlist struct {
	URI    string
	Name   string
	Owner  string
	Length int
}
