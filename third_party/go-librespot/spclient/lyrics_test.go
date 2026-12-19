//go:build test_unit

package spclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/stretchr/testify/require"
)

// newLyricsTestClient is a Spclient talking to a server that answers lyrics
// requests with handle.
func newLyricsTestClient(t *testing.T, handle http.HandlerFunc) *Spclient {
	t.Helper()
	srv := httptest.NewServer(handle)
	t.Cleanup(srv.Close)

	base, err := url.Parse(srv.URL + "/")
	require.NoError(t, err)
	lyricsPlatform.Store(0)
	t.Cleanup(func() { lyricsPlatform.Store(0) })

	return &Spclient{
		log:     &librespot.NullLogger{},
		client:  srv.Client(),
		baseUrl: base,
		accessToken: func(context.Context, bool) (string, error) {
			return "token", nil
		},
	}
}

const lyricsBody = `{"lyrics": {"syncType": "LINE_SYNCED", "lines": [{"startTimeMs": "1000", "words": "Placeholder"}]}}`

// A refused App-Platform header is followed by the others, and the accepted
// one is tried first next time.
func TestLyricsTriesOtherPlatforms(t *testing.T) {
	var platforms []string
	c := newLyricsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		platform := r.Header.Get("App-Platform")
		platforms = append(platforms, platform)
		if platform != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(lyricsBody))
	})
	id := librespot.SpotifyIdFromGid(librespot.SpotifyIdTypeTrack, make([]byte, 16))

	lyrics, err := c.Lyrics(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, "Placeholder", lyrics.Lines[0].Words)
	require.Equal(t, []string{"WebPlayer", "Linux_x86_64", "Win32_x86_64", ""}, platforms)

	platforms = nil
	_, err = c.Lyrics(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, []string{""}, platforms, "the accepted header comes first")
}

// When every header is refused, the error carries ErrLyricsForbidden and what
// the server said, so callers can fall back and logs explain the refusal.
func TestLyricsRefusedEverywhere(t *testing.T) {
	c := newLyricsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.NotEmpty(t, r.Header.Get("User-Agent"))
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error": "nope"}`))
	})
	id := librespot.SpotifyIdFromGid(librespot.SpotifyIdTypeTrack, make([]byte, 16))

	_, err := c.Lyrics(context.Background(), id)
	require.ErrorIs(t, err, ErrLyricsForbidden)
	require.Contains(t, err.Error(), `App-Platform WebPlayer: {"error": "nope"}`)
	require.Contains(t, err.Error(), `App-Platform none: {"error": "nope"}`)
}

func TestParseSyncedLyrics(t *testing.T) {
	lyrics, err := parseLyrics(strings.NewReader(`{"lyrics": {
		"syncType": "LINE_SYNCED",
		"lines": [
			{"startTimeMs": "1500", "words": "First line", "syllables": [], "endTimeMs": "0"},
			{"startTimeMs": "4200", "words": "♪", "syllables": [], "endTimeMs": "0"}
		],
		"provider": "MusixMatch",
		"providerDisplayName": "Musixmatch"
	}, "colors": {}, "hasVocalRemoval": false}`))
	require.NoError(t, err)

	require.True(t, lyrics.Synced)
	require.Equal(t, "Musixmatch", lyrics.Provider)
	require.Equal(t, []LyricsLine{{StartMs: 1500, Words: "First line"}, {StartMs: 4200, Words: "♪"}}, lyrics.Lines)
}

func TestParseUnsyncedLyrics(t *testing.T) {
	lyrics, err := parseLyrics(strings.NewReader(`{"lyrics": {
		"syncType": "UNSYNCED",
		"lines": [{"startTimeMs": "0", "words": "Only words"}]
	}}`))
	require.NoError(t, err)

	require.False(t, lyrics.Synced)
	require.Equal(t, []LyricsLine{{Words: "Only words"}}, lyrics.Lines)
}

func TestParseLyricsWithoutLines(t *testing.T) {
	_, err := parseLyrics(strings.NewReader(`{"lyrics": {"syncType": "LINE_SYNCED", "lines": []}}`))
	require.ErrorIs(t, err, ErrNoLyrics)
}

func TestParseLyricsWithBadTime(t *testing.T) {
	_, err := parseLyrics(strings.NewReader(`{"lyrics": {"syncType": "LINE_SYNCED", "lines": [{"startTimeMs": "soon", "words": "x"}]}}`))
	require.Error(t, err)
}
