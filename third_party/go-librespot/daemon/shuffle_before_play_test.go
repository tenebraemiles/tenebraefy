//go:build test_unit

package daemon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Shuffle chosen before anything plays is kept for the context played next,
// which loadContext starts shuffled.
func TestShuffleWithoutContextIsKept(t *testing.T) {
	p := newTestAppPlayer(t)
	require.Nil(t, p.state.tracks)

	for _, shuffle := range []bool{true, false} {
		_, err := p.handleApiRequest(ApiRequest{Type: ApiRequestTypeSetShufflingContext, Data: shuffle})
		require.NoError(t, err)
		require.Equal(t, shuffle, p.state.player.Options.ShufflingContext)

		emitted := p.app.server.(*recordingApiServer).emitted
		last := emitted[len(emitted)-1]
		require.Equal(t, ApiEventTypeShuffleContext, last.Type)
		require.Equal(t, ApiEventDataShuffleContext{Value: shuffle}, last.Data)
	}

	require.Empty(t, p.loader.queue, "there is no list to reorder")
}
