// Package engine runs go-librespot's playback daemon inside the process and
// exposes it through typed methods and event channels.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	"github.com/devgianlu/go-librespot/spclient"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// ErrStopped is returned by requests made after the daemon has exited.
var ErrStopped = errors.New("playback engine stopped")

// libraryPageSize is how many playlists are requested per page. The daemon
// fetches the whole library for every page, so pages are large.
const libraryPageSize = 1000

type Options struct {
	// ConfigDir holds the persistent state, including stored credentials.
	ConfigDir string
	// CacheDir holds the encrypted audio file cache.
	CacheDir   string
	DeviceName string
	// Bitrate is the preferred stream quality in kbps, one of
	// daemon.StreamBitrates; zero selects 320.
	Bitrate int
	Log     *slog.Logger
}

type Engine struct {
	app    *daemon.App
	bridge *bridge
	cancel context.CancelFunc

	done chan struct{}
	err  error // written once before done is closed
}

func New(opts Options) (*Engine, error) {
	if err := os.MkdirAll(opts.ConfigDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating config directory: %w", err)
	}

	bitrate := opts.Bitrate
	if bitrate == 0 {
		bitrate = 320
	}

	cfg := &daemon.Config{
		DeviceName:       opts.DeviceName,
		DeviceType:       "computer",
		AudioBackend:     "pulseaudio",
		AudioDevice:      "default",
		MixerControlName: "Master",
		Bitrate:          bitrate,
		VolumeSteps:      100,
		InitialVolume:    100,
		SkipDebounce:     600 * time.Millisecond,
		// The large covers (640 px) are sharp in the album cover view.
		ImageSize: "large",
	}
	cfg.Metadata.Enabled = true
	cfg.Metadata.MaxTracks = 5000
	cfg.Cache.Enabled = true
	cfg.Cache.Dir = opts.CacheDir // the daemon adds an "audio" subdirectory
	cfg.Cache.SizeLimit = 1 << 30
	cfg.Credentials.Type = "device_auth"

	store := &fileStateStore{path: statePath(opts.ConfigDir)}
	if err := ensureDeviceId(store); err != nil {
		return nil, err
	}

	b := newBridge()
	app, err := daemon.New(&daemon.Options{
		Logger:     newLogger(opts.Log),
		Config:     cfg,
		StateStore: store,
		APIServer:  b,
	})
	if err != nil {
		return nil, err
	}

	return &Engine{app: app, bridge: b, done: make(chan struct{})}, nil
}

func statePath(configDir string) string {
	return filepath.Join(configDir, "state.json")
}

// ensureDeviceId stores a random device ID if there is none yet. The daemon
// would generate one itself, but from an unseeded PRNG, so every installation
// would get the same ID and collide in Spotify Connect.
func ensureDeviceId(store *fileStateStore) error {
	state, err := store.Load()
	if err != nil {
		return err
	}
	if state.DeviceId != "" {
		return nil
	}

	id := make([]byte, 20)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	state.DeviceId = hex.EncodeToString(id)
	return store.Save(state)
}

// ForgetCredentials removes the stored login from configDir so that the next
// engine asks the user to log in again. The engine using configDir must be
// closed first, or it may write the credentials back.
func ForgetCredentials(configDir string) error {
	store := &fileStateStore{path: statePath(configDir)}
	state, err := store.Load()
	if err != nil {
		return err
	}
	state.Credentials.Username = ""
	state.Credentials.Data = nil
	return store.Save(state)
}

// Start logs in and runs the daemon in the background. Without stored
// credentials it starts a device authorization flow, whose code arrives on
// AuthCodes.
func (e *Engine) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel

	go func() {
		e.err = e.app.Run(ctx)
		close(e.done)
	}()
}

// Close stops the daemon and waits for it to exit.
func (e *Engine) Close() {
	if e.cancel == nil {
		return
	}
	e.cancel()

	select {
	case <-e.done:
	case <-time.After(5 * time.Second):
	}
}

// Events delivers player events. Events may be dropped if they are not
// consumed fast enough.
func (e *Engine) Events() <-chan *daemon.ApiEvent {
	return e.bridge.events
}

// AuthCodes delivers the device authorization code to show the user, then nil
// once the code is no longer usable.
func (e *Engine) AuthCodes() <-chan *daemon.ApiDeviceAuth {
	return e.bridge.authCode
}

// Done is closed when the daemon exits; Err then reports why.
func (e *Engine) Done() <-chan struct{} {
	return e.done
}

func (e *Engine) Err() error {
	return e.err
}

func (e *Engine) call(ctx context.Context, typ daemon.ApiRequestType, data any) (any, error) {
	req, wait := daemon.NewApiRequest(typ, data)

	select {
	case e.bridge.requests <- req:
	case <-e.done:
		return nil, ErrStopped
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	return wait(ctx)
}

func (e *Engine) Status(ctx context.Context) (*daemon.ApiStatus, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeStatus, nil)
	if err != nil {
		return nil, err
	}
	return resp.(*daemon.ApiStatus), nil
}

// Play starts playing uri, which may be a track or a context such as a
// playlist. For a context, skipTo selects the track to start from.
func (e *Engine) Play(ctx context.Context, uri, skipTo string) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePlay, daemon.ApiPlay{Uri: uri, SkipToUri: skipTo})
	return err
}

func (e *Engine) PlayPause(ctx context.Context) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePlayPause, nil)
	return err
}

func (e *Engine) Next(ctx context.Context) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeNext, daemon.ApiNext{})
	return err
}

func (e *Engine) Prev(ctx context.Context) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePrev, nil)
	return err
}

func (e *Engine) Seek(ctx context.Context, positionMs int64) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSeek, daemon.ApiSeek{Position: positionMs})
	return err
}

// SkipTo jumps to uri within what is playing, keeping the current play order.
// Playing the context again from uri would reshuffle it instead.
func (e *Engine) SkipTo(ctx context.Context, uri string) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeNext, daemon.ApiNext{Uri: &uri})
	return err
}

// SetShuffle turns shuffling of the playing context on or off. It does
// nothing while no context is loaded.
func (e *Engine) SetShuffle(ctx context.Context, shuffle bool) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetShufflingContext, shuffle)
	return err
}

// PlayQueue returns what plays from the current track on, in play order. The
// daemon resolves track metadata in the background, so resolved is false
// until every track has it; call again to get the rest.
func (e *Engine) PlayQueue(ctx context.Context) (queue *model.PlayQueue, resolved bool, err error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypePlayQueue, nil)
	if err != nil {
		return nil, false, err
	}
	pq := resp.(*daemon.ApiPlayQueue)

	queue = &model.PlayQueue{
		ContextURI:  pq.ContextUri,
		ContextName: pq.ContextName,
		Shuffle:     pq.Shuffle,
		Queued:      queueTracks(pq.Queue),
		Next:        queueTracks(pq.Next),
		Complete:    pq.Complete,
	}
	if pq.Current != nil {
		current := queueTrack(*pq.Current)
		queue.Current = &current
	}

	return queue, pq.Cached == pq.Length, nil
}

func queueTrack(item daemon.ApiPlayQueueItem) model.Track {
	if item.Track == nil {
		return model.Track{URI: item.Uri}
	}
	return TrackFromApi(item.Track)
}

func queueTracks(items []daemon.ApiPlayQueueItem) []model.Track {
	tracks := make([]model.Track, 0, len(items))
	for _, item := range items {
		tracks = append(tracks, queueTrack(item))
	}
	return tracks
}

// StreamQuality describes the stream quality setting and what the account
// allows.
type StreamQuality struct {
	// Bitrate is the preferred bitrate in kbps.
	Bitrate int
	// AccountType is the Spotify product, such as "premium", or empty while
	// it is not known yet.
	AccountType string
}

func (e *Engine) StreamQuality(ctx context.Context) (StreamQuality, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeGetStreamQuality, nil)
	if err != nil {
		return StreamQuality{}, err
	}
	q := resp.(*daemon.ApiStreamQuality)
	return StreamQuality{Bitrate: q.Bitrate, AccountType: q.AccountType}, nil
}

// SetStreamQuality sets the preferred bitrate in kbps. The track playing
// keeps its quality; the next one uses the new one.
func (e *Engine) SetStreamQuality(ctx context.Context, bitrate int) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetStreamQuality, bitrate)
	return err
}

// ErrNoLyrics reports a track without lyrics, or whose lyrics are not
// available in the account's country.
var ErrNoLyrics = errors.New("no lyrics for this track")

// Lyrics fetches the lyrics of the track with the given URI. They come from
// the endpoint the Spotify apps use, which is not a public API.
func (e *Engine) Lyrics(ctx context.Context, uri string) (*model.Lyrics, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeLyrics, uri)
	if errors.Is(err, daemon.ErrNotFound) {
		return nil, ErrNoLyrics
	} else if err != nil {
		return nil, err
	}

	src := resp.(*spclient.Lyrics)
	lyrics := &model.Lyrics{Synced: src.Synced, Provider: src.Provider}
	for _, line := range src.Lines {
		lyrics.Lines = append(lyrics.Lines, model.LyricsLine{StartMs: line.StartMs, Text: line.Words})
	}
	return lyrics, nil
}

// RepeatMode is what plays again once it ends.
type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	// RepeatTrack plays the current track again and again.
	RepeatTrack
	// RepeatContext starts the playlist, album or other context over.
	RepeatContext
)

// RepeatModeOf combines the engine's two repeat flags into one mode.
func RepeatModeOf(repeatTrack, repeatContext bool) RepeatMode {
	switch {
	case repeatTrack:
		return RepeatTrack
	case repeatContext:
		return RepeatContext
	default:
		return RepeatOff
	}
}

// SetRepeat sets the repeat mode. It works before anything plays too: the
// engine keeps it for what plays next.
func (e *Engine) SetRepeat(ctx context.Context, mode RepeatMode) error {
	if _, err := e.call(ctx, daemon.ApiRequestTypeSetRepeatingTrack, mode == RepeatTrack); err != nil {
		return err
	}
	_, err := e.call(ctx, daemon.ApiRequestTypeSetRepeatingContext, mode == RepeatContext)
	return err
}

// SetVolume sets the volume from 0 to 100.
func (e *Engine) SetVolume(ctx context.Context, volume int) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetVolume, daemon.ApiSetVolume{Volume: int32(volume)})
	return err
}

// Token returns a Web API access token for the logged-in account.
func (e *Engine) Token(ctx context.Context) (string, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeToken, nil)
	if err != nil {
		return "", err
	}
	return resp.(*daemon.ApiToken).Token, nil
}

// Playlists lists every playlist in the user's library.
func (e *Engine) Playlists(ctx context.Context) ([]model.Playlist, error) {
	var playlists []model.Playlist
	for offset := 0; ; offset += libraryPageSize {
		resp, err := e.call(ctx, daemon.ApiRequestTypeLibraryPlaylists,
			daemon.ApiRequestDataLibraryPlaylists{Offset: offset, Limit: libraryPageSize})
		if err != nil {
			return nil, err
		}

		page := resp.(*daemon.ApiLibraryPlaylists)
		for _, p := range page.Items {
			playlists = append(playlists, model.Playlist{
				URI:    p.Uri,
				Name:   p.Name,
				Owner:  p.OwnerUsername,
				Length: int(p.Length),
			})
		}

		if len(page.Items) == 0 || offset+len(page.Items) >= page.Total {
			return playlists, nil
		}
	}
}

// ContextTracks lists the tracks of a context such as a playlist, an album or
// Liked Songs. The daemon resolves metadata in the background, so complete is
// false until every track has it; call again to get the rest.
func (e *Engine) ContextTracks(ctx context.Context, uri string) (tracks []model.Track, complete bool, err error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeContextTracks, daemon.ApiRequestDataContextTracks{Uri: uri})
	if err != nil {
		return nil, false, err
	}

	listing := resp.(*daemon.ApiContextTracks)
	tracks = make([]model.Track, 0, len(listing.Tracks))
	for _, item := range listing.Tracks {
		if item.Track == nil {
			tracks = append(tracks, model.Track{URI: item.Uri})
			continue
		}
		tracks = append(tracks, TrackFromApi(item.Track))
	}

	return tracks, listing.Ready && listing.Cached == listing.Length, nil
}

// LikedSongsURI is the context URI of a user's Liked Songs.
func LikedSongsURI(username string) string {
	return "spotify:user:" + username + ":collection"
}

func TrackFromApi(t *daemon.ApiTrack) model.Track {
	track := model.Track{
		URI:        t.Uri,
		Name:       t.Name,
		Artists:    t.ArtistNames,
		Album:      t.AlbumName,
		DurationMs: t.Duration,
	}
	if t.AlbumCoverUrl != nil {
		track.CoverURL = *t.AlbumCoverUrl
	}
	return track
}
