package daemon

import (
	"context"

	connectpb "github.com/devgianlu/go-librespot/proto/spotify/connectstate"
)

// ApiRequestTypePlayQueue asks for what plays from the current track on. It
// is answered with an *ApiPlayQueue.
const ApiRequestTypePlayQueue ApiRequestType = "play_queue"

// ApiPlayQueue is what plays from the current track on, in play order:
// shuffled when shuffle is on.
type ApiPlayQueue struct {
	// ContextUri is the context playing, empty when nothing is.
	ContextUri string
	// ContextName is the display name of the context, empty when unknown.
	ContextName string
	// Shuffle reports whether the context is shuffled.
	Shuffle bool

	// Current is the track playing now, nil when nothing is.
	Current *ApiPlayQueueItem
	// Queue holds the tracks queued by the user, which play first.
	Queue []ApiPlayQueueItem
	// Next holds the rest of the context, as far as it is loaded.
	Next []ApiPlayQueueItem
	// Complete reports that Next runs to the end of the context. When false,
	// more tracks follow and are loaded as playback reaches them.
	Complete bool

	// Cached counts the items with metadata. While it is below Length the
	// rest is being resolved in the background; ask again to get it.
	Cached int
	Length int
}

// ApiPlayQueueItem is one entry of the play queue.
type ApiPlayQueueItem struct {
	Uri string
	// Track is nil while its metadata has not been resolved yet.
	Track *ApiTrack
}

// handlePlayQueue answers an ApiRequestTypePlayQueue. The track list may only
// be read from the loader lane, so the order is taken there; it runs as a
// mutation so it is neither dropped nor reordered with the shuffles and queue
// edits ahead of it, and so describes the list as they left it.
func (p *AppPlayer) handlePlayQueue(req ApiRequest) (any, error) {
	list := p.state.tracks
	if list == nil {
		return &ApiPlayQueue{Complete: true}, nil
	}

	reply := apiReply(req)
	p.loader.submit(loaderJob{
		name:  "play queue",
		class: classMutate,
		gen:   p.generation(classMutate),
		reply: reply,
		run: func(context.Context) loaderResult {
			order := list.PlayOrder()

			return loaderResult{commit: func(p *AppPlayer, _ error) {
				// A context load may have replaced the list meanwhile, in
				// which case this order describes nothing that will play.
				if p.state.tracks != list {
					reply.done(nil, ErrSuperseded)
					return
				}

				resp := &ApiPlayQueue{
					ContextUri:  p.state.player.ContextUri,
					ContextName: p.state.player.ContextMetadata["context_description"],
					Shuffle:     p.state.player.Options.ShufflingContext,
					Complete:    order.Complete,
				}

				var missing []string
				item := func(track *connectpb.ProvidedTrack) ApiPlayQueueItem {
					entry := ApiPlayQueueItem{Uri: track.Uri}
					resp.Length++
					if p.meta != nil && p.prodInfo != nil {
						if media := p.meta.cache.get(track.Uri); media != nil {
							entry.Track = p.newApiResponseStatusMedia(media, 0)
							resp.Cached++
							return entry
						}
					}
					missing = append(missing, track.Uri)
					return entry
				}

				if order.Current != nil {
					current := item(order.Current)
					resp.Current = &current
				}
				if len(order.Queue) > 0 {
					resp.Queue = make([]ApiPlayQueueItem, 0, len(order.Queue))
					for _, track := range order.Queue {
						resp.Queue = append(resp.Queue, item(track))
					}
				}
				if len(order.Next) > 0 {
					resp.Next = make([]ApiPlayQueueItem, 0, len(order.Next))
					for _, track := range order.Next {
						resp.Next = append(resp.Next, item(track))
					}
				}

				p.schedulePriorityMetaFetch(missing, "play queue")
				reply.done(resp, nil)
			}}
		},
	})

	return nil, errReplyDeferred
}
