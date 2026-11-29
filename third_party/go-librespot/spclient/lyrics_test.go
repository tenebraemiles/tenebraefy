//go:build test_unit

package spclient

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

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
