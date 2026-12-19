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
	"strings"
	"sync/atomic"

	librespot "github.com/devgianlu/go-librespot"
)

// ErrNoLyrics reports a track without lyrics, or without lyrics available in
// the account's country.
var ErrNoLyrics = errors.New("no lyrics")

// ErrLyricsForbidden reports that Spotify's color-lyrics endpoint refused the
// session with 403 Forbidden for every client identity tried.
var ErrLyricsForbidden = errors.New("lyrics forbidden")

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

type lyricsIdentity struct {
	platform  string
	userAgent string
}

// lyricsIdentities are the App-Platform and User-Agent pairs a lyrics request
// is tried with. Spclient does not set a User-Agent by default (so Go sends
// Go-http-client/...), which Spotify's edge rejects with 403; sending a
// matching User-Agent and trying multiple platforms maximizes compatibility.
var lyricsIdentities = []lyricsIdentity{
	{
		platform:  "WebPlayer",
		userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	},
	{
		platform:  "Linux_x86_64",
		userAgent: fmt.Sprintf("Spotify/%d Linux/0 (PC desktop)", librespot.SpotifyVersionCode),
	},
	{
		platform:  "Win32_x86_64",
		userAgent: fmt.Sprintf("Spotify/%d Win32/0 (PC desktop)", librespot.SpotifyVersionCode),
	},
	{
		platform:  "",
		userAgent: librespot.UserAgent(),
	},
}

// lyricsPlatform is the index in lyricsIdentities of the identity last
// accepted, tried first the next time.
var lyricsPlatform atomic.Int32

// maxLyricsErrorBody bounds how much of a refusal is kept for the error.
const maxLyricsErrorBody = 512

// Lyrics fetches the lyrics of a track from the endpoint the Spotify apps
// use. It is not a public API and may change.
func (c *Spclient) Lyrics(ctx context.Context, id librespot.SpotifyId) (*Lyrics, error) {
	first := int(lyricsPlatform.Load())
	var refusals []string
	for i := range lyricsIdentities {
		idx := (first + i) % len(lyricsIdentities)
		ident := lyricsIdentities[idx]
		lyrics, refusal, err := c.lyricsWith(ctx, id, ident)
		if err != nil {
			return nil, err
		}
		if refusal == "" {
			lyricsPlatform.Store(int32(idx))
			return lyrics, nil
		}

		name := ident.platform
		if name == "" {
			name = "none"
		}
		c.log.Debugf("lyrics refused with App-Platform %s: %s", name, refusal)
		refusals = append(refusals, fmt.Sprintf("App-Platform %s: %s", name, refusal))
	}

	return nil, fmt.Errorf("%w: refused (403) with every App-Platform tried: %s", ErrLyricsForbidden, strings.Join(refusals, "; "))
}

// lyricsWith makes one lyrics request with the given identity headers. A 403
// is not an error: its body is returned as refusal, so that another identity
// can be tried.
func (c *Spclient) lyricsWith(ctx context.Context, id librespot.SpotifyId, ident lyricsIdentity) (_ *Lyrics, refusal string, _ error) {
	header := http.Header{
		"Accept":     {"application/json"},
		"User-Agent": {ident.userAgent},
	}
	if ident.platform != "" {
		header.Set("App-Platform", ident.platform)
	}

	resp, err := c.Request(ctx, http.MethodGet, "/color-lyrics/v2/track/"+id.Base62(),
		url.Values{"format": {"json"}, "vocalRemoval": {"false"}, "market": {"from_token"}},
		header, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		lyrics, err := parseLyrics(resp.Body)
		return lyrics, "", err
	case http.StatusNotFound, http.StatusNoContent:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxLyricsErrorBody))
		return nil, "", ErrNoLyrics
	case http.StatusForbidden:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxLyricsErrorBody))
		refusal = strings.TrimSpace(string(body))
		if refusal == "" {
			refusal = "(empty response)"
		}
		return nil, refusal, nil
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxLyricsErrorBody))
		return nil, "", fmt.Errorf("lyrics request failed with status %d", resp.StatusCode)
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
