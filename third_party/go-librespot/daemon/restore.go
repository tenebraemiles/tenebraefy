package daemon

import (
	"bytes"
	"context"
	"fmt"

	librespot "github.com/devgianlu/go-librespot"
	connectpb "github.com/devgianlu/go-librespot/proto/spotify/connectstate"
)

// ApiRequestTypeRestorePlayback restores a previously saved context, track,
// position, shuffle/repeat options, and user queue in a paused state without
// autoplaying.
const ApiRequestTypeRestorePlayback ApiRequestType = "restore_playback"

// ApiRestorePlayback describes the playback state to restore paused at startup.
type ApiRestorePlayback struct {
	ContextUri    string
	TrackUri      string
	Position      int64
	Shuffle       bool
	RepeatTrack   bool
	RepeatContext bool
	QueuedUris    []string
}

func (p *AppPlayer) anotherDeviceActivelyPlaying() bool {
	c := p.cluster
	if c == nil || c.ActiveDeviceId == "" || c.ActiveDeviceId == p.app.deviceId {
		return false
	}
	ps := c.GetPlayerState()
	return ps != nil && ps.GetIsPlaying() && !ps.GetIsPaused()
}

func (p *AppPlayer) handleRestorePlayback(req ApiRequest) (any, error) {
	data := req.Data.(ApiRestorePlayback)

	// Never clobber playback that already started (e.g. via Connect or user click).
	if p.state.tracks != nil || p.primaryStream != nil || p.anotherDeviceActivelyPlaying() {
		return nil, nil
	}

	targetUri := data.ContextUri
	if targetUri == "" {
		targetUri = data.TrackUri
	}
	if targetUri == "" {
		return nil, nil
	}

	p.setOptions(&data.RepeatContext, &data.RepeatTrack, &data.Shuffle)

	var skipTo skipToFunc
	if data.ContextUri != "" && data.TrackUri != "" && data.ContextUri != data.TrackUri {
		skipToId, err := librespot.SpotifyIdFromUri(data.TrackUri)
		if err != nil {
			p.app.log.WithError(err).Warnf("restore: invalid skip_to_uri %s", data.TrackUri)
			skipToId = nil
		}
		skipTo = func(track *connectpb.ContextTrack) bool {
			if len(track.Uri) > 0 {
				return data.TrackUri == track.Uri
			} else if skipToId != nil && len(track.Gid) > 0 {
				return bytes.Equal(skipToId.Id(), track.Gid)
			}
			return false
		}
	}

	p.loadGen++
	p.loader.submit(loaderJob{
		name:  "restore " + targetUri,
		class: classLoad,
		gen:   p.loadGen,
		reply: apiReply(req),
		run: func(ctx context.Context) loaderResult {
			spotCtx, err := p.sess.Spclient().ContextResolve(ctx, targetUri)
			if err != nil && data.TrackUri != "" && targetUri != data.TrackUri {
				// Context may have been deleted; fall back to restoring the track itself.
				skipTo = nil
				spotCtx, err = p.sess.Spclient().ContextResolve(ctx, data.TrackUri)
			}
			if err != nil {
				return loaderResult{err: fmt.Errorf("failed resolving restore context: %w", err)}
			}

			return loaderResult{commit: func(p *AppPlayer, err error) {
				if err != nil {
					return
				}
				if p.state.tracks != nil || p.primaryStream != nil || p.anotherDeviceActivelyPlaying() {
					return
				}

				queued := make([]*connectpb.ContextTrack, 0, len(data.QueuedUris))
				for _, u := range data.QueuedUris {
					if u == "" {
						continue
					}
					p.state.queueID++
					queued = append(queued, &connectpb.ContextTrack{
						Uri: u,
						Uid: fmt.Sprintf("q%d", p.state.queueID),
					})
				}

				p.state.takeOver()
				p.state.setPaused(true)
				p.state.player.Suppressions = &connectpb.Suppressions{}
				p.state.player.PlayOrigin = &connectpb.PlayOrigin{
					FeatureIdentifier: "go-librespot",
					FeatureVersion:    librespot.VersionNumberString(),
				}

				p.loadContextWithQueue(spotCtx, skipTo, queued, true, true, func(err error) {
					if err != nil {
						p.app.log.WithError(err).Warn("restore: failed loading context")
						return
					}
					if data.Position > 0 {
						if seekErr := p.seek(data.Position); seekErr != nil {
							p.app.log.WithError(seekErr).Warnf("restore: failed seeking to %dms", data.Position)
						}
					}
					p.state.setPaused(true)
				})
			}}
		},
	})

	return nil, errReplyDeferred
}
