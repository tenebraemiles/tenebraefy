# Patched dependencies

## go-librespot

`go-librespot/` is [go-librespot](https://github.com/devgianlu/go-librespot)
v0.10.8, used through a `replace` directive in `go.mod`. It is patched to
expose the play order, which the Playing Now panel shows, to change the
stream quality while running, to list empty contexts as empty, to accept
shuffle before anything plays, and to fetch lyrics. Upstream keeps the play order internal and reads
the quality only from its startup configuration.

Changes from v0.10.8:

- `tracks/paged-list.go`: records when the last page of a context has been
  loaded (`exhausted`).
- `tracks/tracks.go`: adds `List.PlayOrder`, which returns the current track,
  the user's queue and the rest of the context in play order, without
  fetching. `ToggleShuffle` restores `exhausted` along with the list when an
  unshuffle fails.
- `daemon/play_queue.go` (new): the `play_queue` API request, answered on the
  loader lane like the other track list accesses.
- `daemon/app.go`: keeps the preferred bitrate in an atomic field,
  `App.bitrate`, initialized from `Config.Bitrate`.
- `daemon/controls.go`: both stream loads read `App.bitrate` instead of
  `Config.Bitrate`. `setOptions` keeps a shuffle choice made while no context
  is loaded, so the next context starts shuffled; upstream ignores it.
  `ApiEventDataPlaying` carries the actual stream `Position` so synced lyrics
  and progress bars re-anchor when audio starts or resumes.
- `daemon/stream_quality.go` (new): the `get_stream_quality` request (bitrate,
  account type, lossless support) and `set_stream_quality`, which also drops
  a next track prefetched at the old bitrate.
- `spclient/context_resolver.go`: reports a context without tracks with the
  `ErrEmptyContext` sentinel.
- `daemon/track_meta_cache.go`: lists such a context as ready and empty,
  instead of leaving its listing not ready for ever. An empty Liked Songs
  depends on this.
- `spclient/lyrics.go` (new): `Spclient.Lyrics`, which fetches a track's
  lyrics from the endpoint the Spotify apps use (`color-lyrics/v2`). It is not
  a public API and may change. Requests send matching `App-Platform` and
  `User-Agent` headers; on a 403 the other identities are tried and the one
  accepted is remembered; when all are refused, `ErrLyricsForbidden` is
  returned with the server's replies.
- `daemon/lyrics.go` (new): the `lyrics` request (maps `ErrNoLyrics` to
  `ErrNotFound` and `ErrLyricsForbidden` to `ErrForbidden`).
- `spclient/profile.go` & `daemon/profile.go` (new): `Spclient.UserProfile`
  and the `user_profile` request, fetching the logged-in user's display name,
  avatar URL, and recently played artists via `user-profile-view/v3` so it does
  not hit Web API rate limits.
- `spclient/library_write.go`: adds `Spclient.PlaylistRename` using
  `Op_UPDATE_LIST_ATTRIBUTES`.
- `daemon/browse.go` (new): `home`, `album_detail`, `artist_detail`,
  `set_album_saved`, `set_artist_followed`, `track_meta`, and `playlist_rename`
  requests backed by `spclient` (`ExtendedMetadata`, `CollectionWrite`,
  `CollectionContains`, `user-profile-view/v3`, `playlist/v2`) to avoid
  `api.spotify.com` 429 rate limits.
- `daemon/restore.go` (new) & `daemon/controls.go`: `restore_playback` request
  and `loadContextWithQueue`, restoring a saved context, track, position,
  options, and user-queued tracks in a paused state without autoplaying.
- `daemon/player.go`: dispatches the new requests.
- Tests: `tracks/tracks_internal_test.go` (`TestPlayOrder*`),
  `daemon/play_queue_test.go`, `daemon/stream_quality_test.go`,
  `daemon/empty_context_test.go`, `daemon/shuffle_before_play_test.go`,
  `daemon/lyrics_test.go` and `spclient/lyrics_test.go`.

The requests are only available in-process; the HTTP API is unchanged.

Run the patched tests with:

```sh
go test -tags test_unit github.com/devgianlu/go-librespot/daemon github.com/devgianlu/go-librespot/tracks github.com/devgianlu/go-librespot/spclient
```

To upgrade, replace the directory with the new release and reapply the
changes above.
