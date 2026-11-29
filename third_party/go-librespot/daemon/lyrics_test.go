//go:build test_unit

package daemon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Only tracks have lyrics: anything else is answered at once, without a
// session or a request.
func TestLyricsOfNonTrack(t *testing.T) {
	p := newTestAppPlayer(t)

	for _, uri := range []string{"spotify:episode:4rOoJ6Egrf8K2IrywzwOMk", "not a uri", ""} {
		_, err := p.handleLyrics(ApiRequest{Type: ApiRequestTypeLyrics, Data: uri})
		require.ErrorIs(t, err, ErrNotFound, uri)
	}
}
