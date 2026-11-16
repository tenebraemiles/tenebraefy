package daemon

import (
	"slices"

	"github.com/devgianlu/go-librespot/playplay"
)

const (
	// ApiRequestTypeGetStreamQuality asks for the stream quality settings and
	// what the account allows. It is answered with an *ApiStreamQuality.
	ApiRequestTypeGetStreamQuality ApiRequestType = "get_stream_quality"
	// ApiRequestTypeSetStreamQuality sets the preferred bitrate, given as an
	// int that must be one of StreamBitrates. Tracks loaded from then on use
	// it; the one playing keeps its stream.
	ApiRequestTypeSetStreamQuality ApiRequestType = "set_stream_quality"
)

// StreamBitrates are the bitrates, in kbps, that Spotify encodes every track
// in. A bitrate a track lacks falls back to the nearest one it has.
var StreamBitrates = []int{96, 160, 320}

// ApiStreamQuality describes the stream quality settings.
type ApiStreamQuality struct {
	// Bitrate is the preferred bitrate in kbps.
	Bitrate int
	// AccountType is the account's Spotify product, such as "premium" or
	// "free", or empty if Spotify has not reported it yet.
	AccountType string
	// FlacSupported reports whether lossless playback is possible. It needs
	// a PlayPlay implementation, which this build may not include.
	FlacSupported bool
}

func (p *AppPlayer) handleGetStreamQuality() *ApiStreamQuality {
	resp := &ApiStreamQuality{
		Bitrate:       int(p.app.bitrate.Load()),
		FlacSupported: p.app.cfg.FlacEnabled && playplay.Plugin.IsSupported(),
	}
	if p.prodInfo != nil && len(p.prodInfo.Products) > 0 {
		resp.AccountType = p.prodInfo.Products[0].Type
	}
	return resp
}

func (p *AppPlayer) handleSetStreamQuality(bitrate int) error {
	if !slices.Contains(StreamBitrates, bitrate) {
		return ErrBadRequest
	}
	if int(p.app.bitrate.Swap(int32(bitrate))) == bitrate {
		return nil
	}

	// The next track may already be prefetched at the old bitrate. Fetch it
	// again so that it is the first to play at the new one.
	if p.secondaryStream != nil {
		p.invalidateUpcoming()
		p.schedulePrefetchNext()
	}
	return nil
}
