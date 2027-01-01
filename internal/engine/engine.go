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
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	"github.com/devgianlu/go-librespot/mpris"
	"github.com/devgianlu/go-librespot/player"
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
	Bitrate                int
	NormalisationDisabled  bool
	NormalisationAlbumGain bool
	CrossfadeMs            int
	DisableAutoplay        bool
	Equalizer              player.EqualizerConfig
	Log                    *slog.Logger
}

type Engine struct {
	app    *daemon.App
	bridge *bridge
	runCtx context.Context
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
		DeviceName:                opts.DeviceName,
		DeviceType:                "computer",
		AudioBackend:              defaultAudioBackend(runtime.GOOS),
		AudioDevice:               "default",
		MixerControlName:          "Master",
		Bitrate:                   bitrate,
		VolumeSteps:               100,
		InitialVolume:             100,
		NormalisationDisabled:     opts.NormalisationDisabled,
		NormalisationUseAlbumGain: opts.NormalisationAlbumGain,
		CrossfadeDuration:         opts.CrossfadeMs,
		DisableAutoplay:           opts.DisableAutoplay,
		SkipDebounce:              600 * time.Millisecond,
		// The large covers (640 px) are sharp in the album cover view.
		ImageSize: "large",
	}
	cfg.Metadata.Enabled = true
	cfg.Metadata.MaxTracks = 5000
	cfg.Search.Enabled = true
	cfg.Cache.Enabled = true
	cfg.Cache.Dir = opts.CacheDir // the daemon adds an "audio" subdirectory
	cfg.Cache.SizeLimit = 1 << 30
	cfg.Credentials.Type = "device_auth"

	store := &fileStateStore{path: statePath(opts.ConfigDir)}
	if err := ensureDeviceId(store); err != nil {
		return nil, err
	}

	logger := newLogger(opts.Log)
	mediaPlayer, err := mpris.NewServer(logger)
	if err != nil {
		opts.Log.Warn("failed starting MPRIS server", "error", err)
	}

	b := newBridge()
	app, err := daemon.New(&daemon.Options{
		Logger:      logger,
		Config:      cfg,
		StateStore:  store,
		APIServer:   b,
		MediaPlayer: mediaPlayer,
		Equalizer:   opts.Equalizer,
	})
	if err != nil {
		return nil, err
	}

	return &Engine{app: app, bridge: b, done: make(chan struct{})}, nil
}

func statePath(configDir string) string {
	return filepath.Join(configDir, "state.json")
}

// defaultAudioBackend picks the native playback backend for goos.
func defaultAudioBackend(goos string) string {
	switch goos {
	case "windows":
		return "wasapi"
	case "darwin":
		return "audio-toolbox"
	default:
		return "pulseaudio"
	}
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
	e.runCtx = ctx
	e.cancel = cancel

	go func() {
		defer cancel()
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

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-e.done:
	case <-timer.C:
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

	if e.runCtx == nil {
		return wait(ctx)
	}
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(e.runCtx, cancel)
	defer stop()

	resp, err := wait(callCtx)
	if err != nil && ctx.Err() == nil && e.runCtx.Err() != nil {
		return nil, ErrStopped
	}
	return resp, err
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

// RestorePlayback loads a saved playback session (context, track, position,
// options, and user-queued tracks) in a paused state without autoplaying.
func (e *Engine) RestorePlayback(ctx context.Context, sess model.PlaybackSession) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeRestorePlayback, daemon.ApiRestorePlayback{
		ContextUri:    sess.ContextURI,
		TrackUri:      sess.Track.URI,
		Position:      sess.PositionMs,
		Shuffle:       sess.Shuffle,
		RepeatTrack:   sess.RepeatTrack,
		RepeatContext: sess.RepeatContext,
		QueuedUris:    sess.QueuedURIs,
	})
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
// SetEqualizer updates the live 10-band DSP equalizer immediately without
// interrupting or reconnecting playback.
func (e *Engine) SetEqualizer(cfg player.EqualizerConfig) {
	if e != nil && e.app != nil {
		e.app.SetEqualizer(cfg)
	}
}

// SetVisualizerActive enables or disables post-EQ audio capture for the live
// spectrum visualizer.
func (e *Engine) SetVisualizerActive(on bool) {
	if e != nil && e.app != nil {
		e.app.SetVisualizerActive(on)
	}
}

// SnapshotAudio copies the most recent mono PCM samples into dst and returns
// the monotonic frame counter.
func (e *Engine) SnapshotAudio(dst []float32) uint64 {
	if e == nil || e.app == nil {
		clear(dst)
		return 0
	}
	return e.app.SnapshotAudio(dst)
}

func (e *Engine) SetStreamQuality(ctx context.Context, bitrate int) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetStreamQuality, bitrate)
	return err
}

// ErrNoLyrics reports a track without lyrics, or whose lyrics are not
// available in the account's country.
var ErrNoLyrics = errors.New("no lyrics for this track")

// ErrLyricsForbidden reports that Spotify's lyrics endpoint refused the
// session with HTTP 403.
var ErrLyricsForbidden = errors.New("lyrics forbidden by Spotify")

// Lyrics fetches the lyrics of the track with the given URI. They come from
// the endpoint the Spotify apps use, which is not a public API.
func (e *Engine) Lyrics(ctx context.Context, uri string) (*model.Lyrics, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeLyrics, uri)
	switch {
	case errors.Is(err, daemon.ErrNotFound):
		return nil, ErrNoLyrics
	case errors.Is(err, daemon.ErrForbidden):
		return nil, fmt.Errorf("%w: %v", ErrLyricsForbidden, err)
	case err != nil:
		return nil, err
	}

	src := resp.(*spclient.Lyrics)
	lyrics := &model.Lyrics{
		Synced:   src.Synced,
		Provider: src.Provider,
		Lines:    make([]model.LyricsLine, len(src.Lines)),
	}
	for i, line := range src.Lines {
		lyrics.Lines[i] = model.LyricsLine{StartMs: line.StartMs, Text: line.Words}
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

// AddToQueue appends uri to the user's playback queue.
func (e *Engine) AddToQueue(ctx context.Context, uri string) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeAddToQueue, daemon.ApiAddToQueue{Uri: uri})
	return err
}

// SetLiked adds or removes track URIs from Liked Songs.
func (e *Engine) SetLiked(ctx context.Context, uris []string, liked bool) error {
	if len(uris) == 0 {
		return nil
	}
	_, err := e.call(ctx, daemon.ApiRequestTypeSetLiked, daemon.ApiSetLiked{Uris: uris, Liked: liked})
	return err
}

// GetLiked reports which of uris are in the user's Liked Songs.
func (e *Engine) GetLiked(ctx context.Context, uris []string) (map[string]bool, error) {
	result := make(map[string]bool, len(uris))
	if len(uris) == 0 {
		return result, nil
	}
	// The daemon accepts up to 50 URIs per request.
	for i := 0; i < len(uris); i += 50 {
		batch := uris[i:min(i+50, len(uris))]
		resp, err := e.call(ctx, daemon.ApiRequestTypeGetLiked, batch)
		if err != nil {
			return nil, err
		}
		states := resp.(*daemon.ApiLikedStates)
		for _, item := range states.Items {
			result[item.Uri] = item.Liked
		}
	}
	return result, nil
}

// PlaylistAddTracks appends track URIs to a user playlist.
func (e *Engine) PlaylistAddTracks(ctx context.Context, playlistURI string, uris []string) error {
	if len(uris) == 0 {
		return nil
	}
	_, err := e.call(ctx, daemon.ApiRequestTypePlaylistAddTracks, daemon.ApiPlaylistAddTracks{
		PlaylistUri: playlistURI,
		Uris:        uris,
	})
	return err
}

// PlaylistRemoveTrack removes trackURI from playlistURI (at position when non-nil).
func (e *Engine) PlaylistRemoveTrack(ctx context.Context, playlistURI, trackURI string, position *int) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePlaylistRemoveTrack, daemon.ApiPlaylistRemoveTrack{
		PlaylistUri: playlistURI,
		Uri:         trackURI,
		Position:    position,
	})
	return err
}

// CreatePlaylist creates a new playlist via spclient (avoiding Web API rate limits).
func (e *Engine) CreatePlaylist(ctx context.Context, name string) (string, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypePlaylistCreate, daemon.ApiPlaylistCreate{Name: name})
	if err != nil {
		return "", err
	}
	return resp.(*daemon.ApiPlaylistCreated).Uri, nil
}

// RemovePlaylist removes a playlist from the user's library via spclient.
func (e *Engine) RemovePlaylist(ctx context.Context, playlistURI string) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePlaylistRemove, daemon.ApiPlaylistRemove{PlaylistUri: playlistURI})
	return err
}

// RenamePlaylist updates a playlist's name via spclient (avoiding Web API rate limits).
func (e *Engine) RenamePlaylist(ctx context.Context, playlistURI, name string) error {
	_, err := e.call(ctx, daemon.ApiRequestTypePlaylistRename, daemon.ApiPlaylistRename{
		PlaylistUri: playlistURI,
		Name:        name,
	})
	return err
}

// Home returns spclient-backed Home data (top/liked tracks and top/recently
// played artists) without hitting api.spotify.com Web API rate limits.
func (e *Engine) Home(ctx context.Context) (*model.HomeData, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeHome, nil)
	if err != nil {
		return nil, err
	}
	src := resp.(*daemon.ApiHomeData)
	out := &model.HomeData{
		TopTracks:  make([]model.Track, 0, len(src.TopTracks)),
		TopArtists: make([]model.Artist, 0, len(src.TopArtists)),
	}
	for i := range src.TopTracks {
		out.TopTracks = append(out.TopTracks, TrackFromApi(&src.TopTracks[i]))
	}
	for _, a := range src.TopArtists {
		img := ""
		if a.ImageUrl != nil {
			img = *a.ImageUrl
		}
		out.TopArtists = append(out.TopArtists, model.Artist{
			URI:       a.Uri,
			Name:      a.Name,
			Followers: a.Followers,
			ImageURL:  img,
		})
	}
	return out, nil
}

// AlbumDetail fetches an album's metadata, track list, and saved state via
// spclient (avoiding Web API rate limits).
func (e *Engine) AlbumDetail(ctx context.Context, albumURI string) (*model.AlbumDetail, bool, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeAlbumDetail, albumURI)
	if err != nil {
		return nil, false, err
	}
	src := resp.(*daemon.ApiAlbumDetail)
	tracks := make([]model.Track, 0, len(src.Tracks))
	for i := range src.Tracks {
		tracks = append(tracks, TrackFromApi(&src.Tracks[i]))
	}
	return &model.AlbumDetail{
		Album:  browseAlbumToModel(src.ApiBrowseAlbum),
		Tracks: tracks,
	}, src.Saved, nil
}

// ArtistDetail fetches an artist's metadata, follow state, popular tracks, and
// discography via spclient (avoiding Web API rate limits).
func (e *Engine) ArtistDetail(ctx context.Context, artistURI string) (*model.ArtistDetail, bool, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeArtistDetail, artistURI)
	if err != nil {
		return nil, false, err
	}
	src := resp.(*daemon.ApiArtistDetail)
	img := ""
	if src.ImageUrl != nil {
		img = *src.ImageUrl
	}
	topTracks := make([]model.Track, 0, len(src.TopTracks))
	for i := range src.TopTracks {
		topTracks = append(topTracks, TrackFromApi(&src.TopTracks[i]))
	}
	albums := make([]model.Album, 0, len(src.Albums))
	for _, a := range src.Albums {
		albums = append(albums, browseAlbumToModel(a))
	}
	return &model.ArtistDetail{
		Artist: model.Artist{
			URI:      src.Uri,
			Name:     src.Name,
			ImageURL: img,
		},
		TopTracks: topTracks,
		Albums:    albums,
	}, src.Followed, nil
}

// SetAlbumSaved adds or removes albumURI from the user's saved albums via spclient.
func (e *Engine) SetAlbumSaved(ctx context.Context, albumURI string, saved bool) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetAlbumSaved, daemon.ApiSetCollectionItem{
		Uri:   albumURI,
		Saved: saved,
	})
	return err
}

// SetArtistFollowed follows or unfollows artistURI via spclient.
func (e *Engine) SetArtistFollowed(ctx context.Context, artistURI string, followed bool) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeSetArtistFollowed, daemon.ApiSetCollectionItem{
		Uri:   artistURI,
		Saved: followed,
	})
	return err
}

// TrackMeta fetches metadata for a single track URI via spclient.
func (e *Engine) TrackMeta(ctx context.Context, trackURI string) (model.Track, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeTrackMeta, trackURI)
	if err != nil {
		return model.Track{}, err
	}
	return TrackFromApi(resp.(*daemon.ApiTrack)), nil
}

func browseAlbumToModel(item daemon.ApiBrowseAlbum) model.Album {
	cover := ""
	if item.ImageUrl != nil {
		cover = *item.ImageUrl
	}
	return model.Album{
		URI:         item.Uri,
		Name:        item.Name,
		Artists:     item.ArtistNames,
		ArtistURIs:  item.ArtistUris,
		ReleaseDate: item.ReleaseDate,
		AlbumType:   item.AlbumType,
		TotalTracks: item.TotalTracks,
		CoverURL:    cover,
	}
}

// Search queries tracks, albums, artists, and playlists concurrently through
// go-librespot's internal Pathfinder API (avoiding api.spotify.com 429 rate limits).
func (e *Engine) Search(ctx context.Context, query string) (*model.SearchResults, error) {
	const limit = 25
	req := daemon.ApiRequestDataSearch{Query: query, Offset: 0, Limit: limit}

	var (
		tracksResp    *daemon.ApiSearchTracks
		albumsResp    *daemon.ApiSearchAlbums
		artistsResp   *daemon.ApiSearchArtists
		playlistsResp *daemon.ApiSearchPlaylists
		tErr, alErr   error
		arErr, plErr  error
		wg            sync.WaitGroup
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		var r any
		if r, tErr = e.call(ctx, daemon.ApiRequestTypeSearchTracks, req); tErr == nil {
			tracksResp = r.(*daemon.ApiSearchTracks)
		}
	}()
	go func() {
		defer wg.Done()
		var r any
		if r, alErr = e.call(ctx, daemon.ApiRequestTypeSearchAlbums, req); alErr == nil {
			albumsResp = r.(*daemon.ApiSearchAlbums)
		}
	}()
	go func() {
		defer wg.Done()
		var r any
		if r, arErr = e.call(ctx, daemon.ApiRequestTypeSearchArtists, req); arErr == nil {
			artistsResp = r.(*daemon.ApiSearchArtists)
		}
	}()
	go func() {
		defer wg.Done()
		var r any
		if r, plErr = e.call(ctx, daemon.ApiRequestTypeSearchPlaylists, req); plErr == nil {
			playlistsResp = r.(*daemon.ApiSearchPlaylists)
		}
	}()
	wg.Wait()

	if tErr != nil && alErr != nil && arErr != nil && plErr != nil {
		return nil, tErr
	}

	out := &model.SearchResults{}
	if tracksResp != nil {
		out.Tracks = make([]model.Track, 0, len(tracksResp.Items))
		for _, item := range tracksResp.Items {
			cover := ""
			if item.AlbumCoverUrl != nil {
				cover = *item.AlbumCoverUrl
			}
			out.Tracks = append(out.Tracks, model.Track{
				URI:        item.Uri,
				Name:       item.Name,
				Artists:    item.ArtistNames,
				ArtistURIs: item.ArtistUris,
				Album:      item.AlbumName,
				AlbumURI:   item.AlbumUri,
				DurationMs: item.Duration,
				CoverURL:   cover,
			})
		}
	}
	if albumsResp != nil {
		out.Albums = make([]model.Album, 0, len(albumsResp.Items))
		for _, item := range albumsResp.Items {
			out.Albums = append(out.Albums, libraryAlbumToModel(item))
		}
	}
	if artistsResp != nil {
		out.Artists = make([]model.Artist, 0, len(artistsResp.Items))
		for _, item := range artistsResp.Items {
			out.Artists = append(out.Artists, libraryArtistToModel(item))
		}
	}
	if playlistsResp != nil {
		out.Playlists = make([]model.Playlist, 0, len(playlistsResp.Items))
		for _, item := range playlistsResp.Items {
			cover := ""
			if item.ImageUrl != nil {
				cover = *item.ImageUrl
			}
			out.Playlists = append(out.Playlists, model.Playlist{
				URI:         item.Uri,
				Name:        item.Name,
				Description: item.Description,
				Owner:       item.OwnerUsername,
				CoverURL:    cover,
				Length:      -1,
			})
		}
	}
	return out, nil
}

// SavedAlbums lists all albums saved in the user's library via spclient.
func (e *Engine) SavedAlbums(ctx context.Context) ([]model.Album, error) {
	var albums []model.Album
	for offset := 0; ; {
		resp, err := e.call(ctx, daemon.ApiRequestTypeLibraryAlbums,
			daemon.ApiRequestDataLibraryPage{Offset: offset, Limit: 200})
		if err != nil {
			return nil, err
		}
		page := resp.(*daemon.ApiLibraryAlbums)
		if albums == nil && page.Total > 0 {
			albums = make([]model.Album, 0, page.Total)
		}
		for _, item := range page.Items {
			albums = append(albums, libraryAlbumToModel(item))
		}
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			return albums, nil
		}
	}
}

// FollowedArtists lists all artists followed by the user via spclient.
func (e *Engine) FollowedArtists(ctx context.Context) ([]model.Artist, error) {
	var artists []model.Artist
	for offset := 0; ; {
		resp, err := e.call(ctx, daemon.ApiRequestTypeLibraryArtists,
			daemon.ApiRequestDataLibraryPage{Offset: offset, Limit: 200})
		if err != nil {
			return nil, err
		}
		page := resp.(*daemon.ApiLibraryArtists)
		if artists == nil && page.Total > 0 {
			artists = make([]model.Artist, 0, page.Total)
		}
		for _, item := range page.Items {
			artists = append(artists, libraryArtistToModel(item))
		}
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			return artists, nil
		}
	}
}

// Devices returns the Spotify Connect devices from the daemon's live Cluster
// state (zero Web API calls).
func (e *Engine) Devices(ctx context.Context) ([]model.Device, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeConnectDevices, nil)
	if err != nil {
		return nil, err
	}
	cd := resp.(*daemon.ApiConnectDevices)
	devices := make([]model.Device, 0, len(cd.Devices))
	for _, d := range cd.Devices {
		if d.IsOffline {
			continue
		}
		devices = append(devices, model.Device{
			ID:            d.Id,
			Name:          d.Name,
			Type:          d.Type,
			IsActive:      d.IsActive,
			IsRestricted:  !d.CanTransfer,
			VolumePercent: int(d.Volume) * 100 / 65535,
		})
	}
	return devices, nil
}

// TransferPlayback moves playback to deviceID via spclient's Connect control.
func (e *Engine) TransferPlayback(ctx context.Context, deviceID string, play bool) error {
	_, err := e.call(ctx, daemon.ApiRequestTypeConnectTransfer, daemon.ApiConnectTransfer{
		DeviceId: deviceID,
		Paused:   !play,
	})
	return err
}

func libraryAlbumToModel(item daemon.ApiLibraryAlbum) model.Album {
	cover := ""
	if item.ImageUrl != nil {
		cover = *item.ImageUrl
	}
	year := ""
	if item.Year > 0 {
		year = strconv.Itoa(item.Year)
	}
	return model.Album{
		URI:         item.Uri,
		Name:        item.Name,
		Artists:     item.ArtistNames,
		ReleaseDate: year,
		CoverURL:    cover,
	}
}

func libraryArtistToModel(item daemon.ApiLibraryArtist) model.Artist {
	img := ""
	if item.ImageUrl != nil {
		img = *item.ImageUrl
	}
	return model.Artist{
		URI:      item.Uri,
		Name:     item.Name,
		ImageURL: img,
	}
}

// Token returns a Web API access token for the logged-in account.
func (e *Engine) Token(ctx context.Context) (string, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeToken, nil)
	if err != nil {
		return "", err
	}
	return resp.(*daemon.ApiToken).Token, nil
}

// UserProfile is the logged-in user's display name and avatar URL fetched
// through Spotify's internal spclient service.
type UserProfile struct {
	Name     string
	ImageURL string
}

// Profile returns the logged-in user's display name and avatar image URL
// through spclient (avoiding Web API rate limits).
func (e *Engine) Profile(ctx context.Context) (*UserProfile, error) {
	resp, err := e.call(ctx, daemon.ApiRequestTypeUserProfile, nil)
	if err != nil {
		return nil, err
	}
	p := resp.(*spclient.UserProfile)
	return &UserProfile{Name: p.Name, ImageURL: p.ImageURL}, nil
}

// Playlists lists every playlist in the user's library.
func (e *Engine) Playlists(ctx context.Context) ([]model.Playlist, error) {
	var playlists []model.Playlist
	for offset := 0; ; {
		resp, err := e.call(ctx, daemon.ApiRequestTypeLibraryPlaylists,
			daemon.ApiRequestDataLibraryPage{Offset: offset, Limit: libraryPageSize})
		if err != nil {
			return nil, err
		}

		page := resp.(*daemon.ApiLibraryPlaylists)
		if playlists == nil && page.Total > 0 {
			playlists = make([]model.Playlist, 0, page.Total)
		}
		for _, p := range page.Items {
			playlists = append(playlists, model.Playlist{
				URI:    p.Uri,
				Name:   p.Name,
				Owner:  p.OwnerUsername,
				Length: int(p.Length),
			})
		}

		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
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
		URI:         t.Uri,
		Name:        t.Name,
		Artists:     t.ArtistNames,
		ArtistURIs:  t.ArtistUris,
		Album:       t.AlbumName,
		AlbumURI:    t.AlbumUri,
		DurationMs:  t.Duration,
		TrackNumber: t.TrackNumber,
	}
	if t.AlbumCoverUrl != nil {
		track.CoverURL = *t.AlbumCoverUrl
	}
	return track
}
