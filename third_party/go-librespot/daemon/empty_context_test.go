//go:build test_unit

package daemon

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/devgianlu/go-librespot/spclient"
	"github.com/devgianlu/go-librespot/tracks"
	"github.com/stretchr/testify/require"
)

// An empty context, such as Liked Songs with nothing liked, is listed as ready
// and empty rather than left not ready for ever.
func TestContextTracksOfEmptyContext(t *testing.T) {
	const liked = "spotify:user:someone:collection"

	var resolved int
	fetch, _ := recordingFetch(echoMetadata)
	p := newMetaTestPlayer(t, fetch, func(_ context.Context, uri string) (tracks.ContextResolver, error) {
		resolved++
		return nil, fmt.Errorf("%w: %s", spclient.ErrEmptyContext, uri)
	})

	list := func() *ApiContextTracks {
		data, err := p.handleApiRequest(ApiRequest{Type: ApiRequestTypeContextTracks, Data: ApiRequestDataContextTracks{Uri: liked}})
		require.NoError(t, err)
		return data.(*ApiContextTracks)
	}

	require.Eventually(t, func() bool { return list().Ready }, 2*time.Second, 10*time.Millisecond)

	resp := list()
	require.Zero(t, resp.Length)
	require.Zero(t, resp.Cached)
	require.Empty(t, resp.Tracks)
	require.Equal(t, 1, resolved, "the empty listing is cached like any other")
}
