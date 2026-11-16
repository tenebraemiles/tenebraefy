# Patched dependencies

## go-librespot

`go-librespot/` is [go-librespot](https://github.com/devgianlu/go-librespot)
v0.10.5, used through a `replace` directive in `go.mod`. It is patched to
expose the play order, which the Playing Now panel shows. The upstream daemon
keeps that order internal.

Changes from v0.10.5:

- `tracks/paged-list.go`: records when the last page of a context has been
  loaded (`exhausted`).
- `tracks/tracks.go`: adds `List.PlayOrder`, which returns the current track,
  the user's queue and the rest of the context in play order, without
  fetching. `ToggleShuffle` restores `exhausted` along with the list when an
  unshuffle fails.
- `daemon/play_queue.go` (new): the `play_queue` API request, answered on the
  loader lane like the other track list accesses.
- `daemon/player.go`: dispatches `play_queue`.
- Tests: `tracks/tracks_internal_test.go` (`TestPlayOrder*`) and
  `daemon/play_queue_test.go`.

The request is only available in-process; the HTTP API is unchanged.

Run the patched tests with:

```sh
go test -tags test_unit github.com/devgianlu/go-librespot/daemon github.com/devgianlu/go-librespot/tracks
```

To upgrade, replace the directory with the new release and reapply the
changes above.
