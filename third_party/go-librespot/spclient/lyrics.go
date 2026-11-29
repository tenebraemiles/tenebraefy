package spclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	librespot "github.com/devgianlu/go-librespot"
)

// ErrNoLyrics reports a track without lyrics, or without lyrics available in
// the account's country.
var ErrNoLyrics = errors.New("no lyrics")

// Lyrics are the lyrics of a track as the Spotify apps show them.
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
	Words   string
}

// Lyrics fetches the lyrics of a track from the endpoint the Spotify apps
// use. It is not a public API and may change.
func (c *Spclient) Lyrics(ctx context.Context, id librespot.SpotifyId) (*Lyrics, error) {
	resp, err := c.Request(ctx, http.MethodGet, "/color-lyrics/v2/track/"+id.Base62(),
		url.Values{"format": {"json"}, "vocalRemoval": {"false"}, "market": {"from_token"}},
		http.Header{"Accept": {"application/json"}, "App-Platform": {"WebPlayer"}},
		nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		return parseLyrics(resp.Body)
	case http.StatusNotFound, http.StatusNoContent:
		return nil, ErrNoLyrics
	default:
		return nil, fmt.Errorf("lyrics request failed with status %d", resp.StatusCode)
	}
}

func parseLyrics(r io.Reader) (*Lyrics, error) {
	var body struct {
		Lyrics struct {
			SyncType string `json:"syncType"`
			Lines    []struct {
				StartTimeMs string `json:"startTimeMs"`
				Words       string `json:"words"`
			} `json:"lines"`
			ProviderDisplayName string `json:"providerDisplayName"`
		} `json:"lyrics"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return nil, fmt.Errorf("failed decoding lyrics: %w", err)
	}

	if len(body.Lyrics.Lines) == 0 {
		return nil, ErrNoLyrics
	}

	lyrics := &Lyrics{
		Synced:   body.Lyrics.SyncType == "LINE_SYNCED",
		Provider: body.Lyrics.ProviderDisplayName,
		Lines:    make([]LyricsLine, 0, len(body.Lyrics.Lines)),
	}
	for _, line := range body.Lyrics.Lines {
		var start int64
		if lyrics.Synced {
			var err error
			if start, err = strconv.ParseInt(line.StartTimeMs, 10, 64); err != nil {
				return nil, fmt.Errorf("invalid lyrics line start %q: %w", line.StartTimeMs, err)
			}
		}
		lyrics.Lines = append(lyrics.Lines, LyricsLine{StartMs: start, Words: line.Words})
	}

	return lyrics, nil
}
