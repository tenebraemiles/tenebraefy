//go:build test_unit

package daemon

import (
	"testing"

	librespot "github.com/devgianlu/go-librespot"
	connectpb "github.com/devgianlu/go-librespot/proto/spotify/connectstate"
	"github.com/devgianlu/go-librespot/tracks"
	"github.com/stretchr/testify/require"
)

const playQueueContextUri = "spotify:playlist:37i9dQZF1DX8vwRmUsEIMT"

func playQueueTestList(t *testing.T, uris ...string) *tracks.List {
	t.Helper()

	page := &connectpb.ContextPage{}
	for _, uri := range uris {
		page.Tracks = append(page.Tracks, &connectpb.ContextTrack{Uri: uri})
	}

	list, err := tracks.NewTrackListFromContext(t.Context(), &librespot.NullLogger{}, nil, &connectpb.Context{
		Uri:   playQueueContextUri,
		Pages: []*connectpb.ContextPage{page},
	})
	require.NoError(t, err)
	require.True(t, list.GoStart(t.Context()))
	return list
}

func itemUris(items []ApiPlayQueueItem) []string {
	uris := make([]string, 0, len(items))
	for _, item := range items {
		uris = append(uris, item.Uri)
	}
	return uris
}

func TestPlayQueueDescribesTheList(t *testing.T) {
	p := newTestAppPlayer(t)

	const second, third = "spotify:track:3CRDbSIZ4r5MsZ0YwxuEkn", "spotify:track:4uLU6hMCjMI75M1A2tKUQC"
	list := playQueueTestList(t, jamTrackUri, second, third)
	list.AddToQueue(&connectpb.ContextTrack{Uri: queuedUri, Uid: "q0"})
	p.state.tracks = list
	p.state.player.ContextUri = playQueueContextUri
	p.state.player.ContextMetadata = map[string]string{"context_description": "Test playlist"}

	req, wait := NewApiRequest(ApiRequestTypePlayQueue, nil)
	_, err := p.handlePlayQueue(req)
	require.ErrorIs(t, err, errReplyDeferred, "the list is read on the loader lane")

	runQueuedJob(t, p)
	data, err := wait(t.Context())
	require.NoError(t, err)

	queue := data.(*ApiPlayQueue)
	require.Equal(t, playQueueContextUri, queue.ContextUri)
	require.Equal(t, "Test playlist", queue.ContextName)
	require.False(t, queue.Shuffle)
	require.Equal(t, jamTrackUri, queue.Current.Uri)
	require.Equal(t, []string{queuedUri}, itemUris(queue.Queue))
	require.Equal(t, []string{second, third}, itemUris(queue.Next))
	require.Equal(t, 4, queue.Length)
	require.Zero(t, queue.Cached, "metadata is disabled")
}

func TestPlayQueueWithoutContext(t *testing.T) {
	p := newTestAppPlayer(t)

	req, _ := NewApiRequest(ApiRequestTypePlayQueue, nil)
	data, err := p.handlePlayQueue(req)
	require.NoError(t, err)
	require.Empty(t, p.loader.queue, "there is no list to read")

	queue := data.(*ApiPlayQueue)
	require.Nil(t, queue.Current)
	require.Empty(t, queue.Next)
}

func TestPlayQueueSupersededByNewContext(t *testing.T) {
	p := newTestAppPlayer(t)
	p.state.tracks = playQueueTestList(t, jamTrackUri)

	req, wait := NewApiRequest(ApiRequestTypePlayQueue, nil)
	_, err := p.handlePlayQueue(req)
	require.ErrorIs(t, err, errReplyDeferred)

	// Another context loads while the request waits on the lane.
	p.state.tracks = playQueueTestList(t, queuedUri)
	runQueuedJob(t, p)

	_, err = wait(t.Context())
	require.ErrorIs(t, err, ErrSuperseded)
}

func TestPlayQueueFastPathDoesNotWaitForStreamLoad(t *testing.T) {
	p := newTestAppPlayer(t)

	const second = "spotify:track:3CRDbSIZ4r5MsZ0YwxuEkn"
	list := playQueueTestList(t, jamTrackUri, second)
	p.state.tracks = list
	p.state.player.ContextUri = playQueueContextUri
	p.publishSnapshot(list.Snapshot(t.Context(), nil))

	// Simulate a slow classLoad audio stream open sitting on the loader lane.
	p.loader.queue = append(p.loader.queue, loaderJob{
		name:  "load track",
		class: classLoad,
	})

	req, _ := NewApiRequest(ApiRequestTypePlayQueue, nil)
	data, err := p.handlePlayQueue(req)
	require.NoError(t, err, "published playOrder answers immediately without queuing behind classLoad")

	queue := data.(*ApiPlayQueue)
	require.Equal(t, jamTrackUri, queue.Current.Uri)
	require.Equal(t, []string{second}, itemUris(queue.Next))
}
