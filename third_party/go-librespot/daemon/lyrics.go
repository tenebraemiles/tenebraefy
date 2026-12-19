package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/spclient"
)

// ApiRequestTypeLyrics asks for the lyrics of the track whose URI is the
// request data, a string. It is answered with a *spclient.Lyrics, with
// ErrNotFound when the track has no lyrics, or with ErrForbidden when the
// endpoint refuses the session.
const ApiRequestTypeLyrics ApiRequestType = "lyrics"

// lyricsTimeout bounds a lyrics fetch made on behalf of an API caller.
const lyricsTimeout = 15 * time.Second

func (p *AppPlayer) handleLyrics(req ApiRequest) (any, error) {
	id, err := librespot.SpotifyIdFromUri(req.Data.(string))
	if err != nil || id.Type() != librespot.SpotifyIdTypeTrack {
		// Only tracks have lyrics; episodes and local files do not.
		return nil, ErrNotFound
	}

	// Nothing here touches player state, so the fetch does not hold up the
	// loop.
	reply := apiReply(req)
	spc := p.sess.Spclient()
	p.goDetached(lyricsTimeout, func(ctx context.Context) {
		lyrics, err := spc.Lyrics(ctx, *id)
		switch {
		case errors.Is(err, spclient.ErrNoLyrics):
			reply.done(nil, ErrNotFound)
		case errors.Is(err, spclient.ErrLyricsForbidden):
			reply.done(nil, fmt.Errorf("%w: %v", ErrForbidden, err))
		default:
			reply.done(lyrics, err)
		}
	})

	return nil, errReplyDeferred
}
