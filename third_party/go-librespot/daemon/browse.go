package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	extmetadatapb "github.com/devgianlu/go-librespot/proto/spotify/extendedmetadata"
	metadatapb "github.com/devgianlu/go-librespot/proto/spotify/metadata"
	"github.com/devgianlu/go-librespot/spclient"
	"google.golang.org/protobuf/types/known/anypb"
)

const (
	ApiRequestTypeHome              ApiRequestType = "home"
	ApiRequestTypeAlbumDetail       ApiRequestType = "album_detail"
	ApiRequestTypeArtistDetail      ApiRequestType = "artist_detail"
	ApiRequestTypeSetAlbumSaved     ApiRequestType = "set_album_saved"
	ApiRequestTypeSetArtistFollowed ApiRequestType = "set_artist_followed"
	ApiRequestTypeTrackMeta         ApiRequestType = "track_meta"
	ApiRequestTypePlaylistRename    ApiRequestType = "playlist_rename"
)

const browseTimeout = 30 * time.Second

// ApiSetCollectionItem is the request payload for saving/unsaving an album or
// following/unfollowing an artist via spclient's collection service.
type ApiSetCollectionItem struct {
	Uri   string
	Saved bool
}

// ApiPlaylistRename is the request payload for renaming a playlist via spclient.
type ApiPlaylistRename struct {
	PlaylistUri string
	Name        string
}

// ApiBrowseAlbum holds album metadata resolved through spclient's extended
// metadata service.
type ApiBrowseAlbum struct {
	Uri         string
	Name        string
	ArtistNames []string
	ArtistUris  []string
	ReleaseDate string
	AlbumType   string
	TotalTracks int
	ImageUrl    *string
}

// ApiAlbumDetail holds an album's metadata, saved state, and full track list.
type ApiAlbumDetail struct {
	ApiBrowseAlbum
	Saved  bool
	Tracks []ApiTrack
}

// ApiArtistDetail holds an artist's metadata, follow state, popular tracks, and
// discography.
type ApiArtistDetail struct {
	Uri       string
	Name      string
	ImageUrl  *string
	Followed  bool
	TopTracks []ApiTrack
	Albums    []ApiBrowseAlbum
}

// ApiHomeArtist is an artist entry shown on the Home page.
type ApiHomeArtist struct {
	Uri       string
	Name      string
	Followers int
	ImageUrl  *string
}

// ApiHomeData holds internal spclient-backed data for the Home page.
type ApiHomeData struct {
	TopTracks  []ApiTrack
	TopArtists []ApiHomeArtist
}

func (p *AppPlayer) handleHome(req ApiRequest) (any, error) {
	reply := apiReply(req)
	spc, username, countryCode, imageUrl := p.sess.Spclient(), p.sess.Username(), p.CountryCode(), p.imageUrlFunc()
	p.goDetached(browseTimeout, func(ctx context.Context) {
		data, err := fetchHomeData(ctx, spc, username, countryCode, imageUrl)
		reply.done(data, err)
	})
	return nil, errReplyDeferred
}

func (p *AppPlayer) handleAlbumDetail(req ApiRequest) (any, error) {
	uri := req.Data.(string)
	reply := apiReply(req)
	spc, username, imageUrl := p.sess.Spclient(), p.sess.Username(), p.imageUrlFunc()
	p.goDetached(browseTimeout, func(ctx context.Context) {
		detail, err := fetchAlbumDetail(ctx, spc, username, uri, imageUrl)
		reply.done(detail, err)
	})
	return nil, errReplyDeferred
}

func (p *AppPlayer) handleArtistDetail(req ApiRequest) (any, error) {
	uri := req.Data.(string)
	reply := apiReply(req)
	spc, username, countryCode, imageUrl := p.sess.Spclient(), p.sess.Username(), p.CountryCode(), p.imageUrlFunc()
	p.goDetached(browseTimeout, func(ctx context.Context) {
		detail, err := fetchArtistDetail(ctx, spc, username, uri, countryCode, imageUrl)
		reply.done(detail, err)
	})
	return nil, errReplyDeferred
}

func (p *AppPlayer) handleSetCollectionItem(req ApiRequest, set string) (any, error) {
	data := req.Data.(ApiSetCollectionItem)
	reply := apiReply(req)
	spc, username := p.sess.Spclient(), p.sess.Username()
	p.goDetached(libraryRequestTimeout, func(ctx context.Context) {
		id, err := librespot.SpotifyIdFromUri(data.Uri)
		if err != nil {
			reply.done(nil, fmt.Errorf("invalid uri %s: %w", data.Uri, err))
			return
		}
		if err := spc.CollectionWrite(ctx, username, set, []string{id.Uri()}, !data.Saved); err != nil {
			reply.done(nil, libraryError("failed updating collection", err))
			return
		}
		reply.done(nil, nil)
	})
	return nil, errReplyDeferred
}

func (p *AppPlayer) handleTrackMeta(req ApiRequest) (any, error) {
	uri := req.Data.(string)
	reply := apiReply(req)
	spc, imageUrl := p.sess.Spclient(), p.imageUrlFunc()
	p.goDetached(browseTimeout, func(ctx context.Context) {
		track, err := fetchTrackMeta(ctx, spc, uri, imageUrl)
		reply.done(track, err)
	})
	return nil, errReplyDeferred
}

func (p *AppPlayer) handlePlaylistRename(req ApiRequest) (any, error) {
	data := req.Data.(ApiPlaylistRename)
	reply := apiReply(req)
	spc, username := p.sess.Spclient(), p.sess.Username()
	p.goDetached(libraryRequestTimeout, func(ctx context.Context) {
		if err := renamePlaylist(ctx, spc, username, data.PlaylistUri, data.Name); err != nil {
			reply.done(nil, libraryError("failed renaming playlist", err))
			return
		}
		reply.done(nil, nil)
	})
	return nil, errReplyDeferred
}

func renamePlaylist(ctx context.Context, spc *spclient.Spclient, username, playlistUri, name string) error {
	id, err := librespot.SpotifyIdFromUri(playlistUri)
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		revision, err := spc.PlaylistRevision(ctx, *id)
		if err == nil {
			err = spc.PlaylistRename(ctx, *id, username, revision, name)
		}
		if !errors.Is(err, spclient.ErrPlaylistConflict) || attempt > 0 {
			return err
		}
	}
}

func fetchTrackMeta(ctx context.Context, spc *spclient.Spclient, trackUri string, imageUrl imageUrlFunc) (*ApiTrack, error) {
	id, err := librespot.SpotifyIdFromUri(trackUri)
	if err != nil {
		return nil, fmt.Errorf("invalid track uri %s: %w", trackUri, err)
	}
	canonical := id.Uri()

	var resolved *metadatapb.Track
	err = fetchEntityMetadata(ctx, spc, []string{canonical}, extmetadatapb.ExtensionKind_TRACK_V4, func(uri string, data *anypb.Any) {
		var tr metadatapb.Track
		if data.UnmarshalTo(&tr) == nil {
			resolved = &tr
		}
	})
	if err != nil {
		return nil, err
	}
	if resolved == nil {
		return nil, ErrNotFound
	}
	t := apiTrackFromProto(canonical, resolved, nil, imageUrl)
	return &t, nil
}

func fetchAlbumDetail(ctx context.Context, spc *spclient.Spclient, username, albumUri string, imageUrl imageUrlFunc) (*ApiAlbumDetail, error) {
	id, err := librespot.SpotifyIdFromUri(albumUri)
	if err != nil {
		return nil, fmt.Errorf("invalid album uri %s: %w", albumUri, err)
	}
	canonical := id.Uri()

	var album *metadatapb.Album
	err = fetchEntityMetadata(ctx, spc, []string{canonical}, extmetadatapb.ExtensionKind_ALBUM_V4, func(uri string, data *anypb.Any) {
		var a metadatapb.Album
		if data.UnmarshalTo(&a) == nil {
			album = &a
		}
	})
	if err != nil {
		return nil, err
	}
	if album == nil {
		return nil, ErrNotFound
	}

	var trackUris []string
	for _, disc := range album.GetDisc() {
		for _, tr := range disc.GetTrack() {
			if u := gidUri(librespot.SpotifyIdTypeTrack, tr.GetGid()); u != "" {
				trackUris = append(trackUris, u)
			}
		}
	}

	var (
		tracksByUri = make(map[string]*metadatapb.Track, len(trackUris))
		saved       bool
		trackErr    error
		wg          sync.WaitGroup
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		if len(trackUris) == 0 {
			return
		}
		trackErr = fetchEntityMetadata(ctx, spc, trackUris, extmetadatapb.ExtensionKind_TRACK_V4, func(uri string, data *anypb.Any) {
			var tr metadatapb.Track
			if data.UnmarshalTo(&tr) == nil {
				tracksByUri[uri] = &tr
			}
		})
	}()
	go func() {
		defer wg.Done()
		if found, cerr := spc.CollectionContains(ctx, username, spclient.CollectionSetLikedSongs, []string{canonical}); cerr == nil && len(found) > 0 {
			saved = found[0]
		}
	}()
	wg.Wait()

	if trackErr != nil && len(tracksByUri) == 0 {
		return nil, trackErr
	}

	base := browseAlbumFromProto(canonical, album, imageUrl)
	tracks := make([]ApiTrack, 0, len(trackUris))
	for i, uri := range trackUris {
		if tr := tracksByUri[uri]; tr != nil {
			t := apiTrackFromProto(uri, tr, &base, imageUrl)
			if t.TrackNumber == 0 {
				t.TrackNumber = i + 1
			}
			tracks = append(tracks, t)
		}
	}
	if base.TotalTracks == 0 {
		base.TotalTracks = len(tracks)
	}

	return &ApiAlbumDetail{
		ApiBrowseAlbum: base,
		Saved:          saved,
		Tracks:         tracks,
	}, nil
}

func fetchArtistDetail(ctx context.Context, spc *spclient.Spclient, username, artistUri, countryCode string, imageUrl imageUrlFunc) (*ApiArtistDetail, error) {
	id, err := librespot.SpotifyIdFromUri(artistUri)
	if err != nil {
		return nil, fmt.Errorf("invalid artist uri %s: %w", artistUri, err)
	}
	canonical := id.Uri()

	var artist *metadatapb.Artist
	err = fetchEntityMetadata(ctx, spc, []string{canonical}, extmetadatapb.ExtensionKind_ARTIST_V4, func(uri string, data *anypb.Any) {
		var a metadatapb.Artist
		if data.UnmarshalTo(&a) == nil {
			artist = &a
		}
	})
	if err != nil {
		return nil, err
	}
	if artist == nil {
		return nil, ErrNotFound
	}

	topTrackUris := pickArtistTopTrackUris(artist, countryCode, 15)
	albumUris := pickArtistAlbumUris(artist, 50)

	var (
		tracksByUri = make(map[string]*metadatapb.Track, len(topTrackUris))
		albumsByUri = make(map[string]*metadatapb.Album, len(albumUris))
		followed    bool
		wg          sync.WaitGroup
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		if len(topTrackUris) == 0 {
			return
		}
		_ = fetchEntityMetadata(ctx, spc, topTrackUris, extmetadatapb.ExtensionKind_TRACK_V4, func(uri string, data *anypb.Any) {
			var tr metadatapb.Track
			if data.UnmarshalTo(&tr) == nil {
				tracksByUri[uri] = &tr
			}
		})
	}()
	go func() {
		defer wg.Done()
		if len(albumUris) == 0 {
			return
		}
		_ = fetchEntityMetadata(ctx, spc, albumUris, extmetadatapb.ExtensionKind_ALBUM_V4, func(uri string, data *anypb.Any) {
			var al metadatapb.Album
			if data.UnmarshalTo(&al) == nil {
				albumsByUri[uri] = &al
			}
		})
	}()
	go func() {
		defer wg.Done()
		if found, cerr := spc.CollectionContains(ctx, username, spclient.CollectionSetArtists, []string{canonical}); cerr == nil && len(found) > 0 {
			followed = found[0]
		}
	}()
	wg.Wait()

	topTracks := make([]ApiTrack, 0, len(topTrackUris))
	for _, uri := range topTrackUris {
		if tr := tracksByUri[uri]; tr != nil {
			topTracks = append(topTracks, apiTrackFromProto(uri, tr, nil, imageUrl))
		}
	}

	albums := make([]ApiBrowseAlbum, 0, len(albumUris))
	for _, uri := range albumUris {
		if al := albumsByUri[uri]; al != nil {
			albums = append(albums, browseAlbumFromProto(uri, al, imageUrl))
		}
	}
	slices.SortStableFunc(albums, func(a, b ApiBrowseAlbum) int {
		return cmp.Compare(b.ReleaseDate, a.ReleaseDate)
	})

	images := artist.GetPortrait()
	if len(images) == 0 {
		images = artist.GetPortraitGroup().GetImage()
	}

	return &ApiArtistDetail{
		Uri:       canonical,
		Name:      artist.GetName(),
		ImageUrl:  imageUrl(images),
		Followed:  followed,
		TopTracks: topTracks,
		Albums:    albums,
	}, nil
}

func fetchHomeData(ctx context.Context, spc *spclient.Spclient, username, countryCode string, imageUrl imageUrlFunc) (*ApiHomeData, error) {
	var (
		profile       *spclient.UserProfile
		profileErr    error
		libArtists    *ApiLibraryArtists
		libArtistsErr error
		likedTracks   []ApiTrack
		likedErr      error
		wg            sync.WaitGroup
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		profile, profileErr = spc.UserProfile(ctx, username)
	}()
	go func() {
		defer wg.Done()
		libArtists, libArtistsErr = fetchLibraryArtists(ctx, spc, username, imageUrl, 0, 30)
	}()
	go func() {
		defer wg.Done()
		uris, err := fetchCollectionUris(ctx, spc, username, spclient.CollectionSetLikedSongs, "spotify:track:")
		if err != nil {
			likedErr = err
			return
		}
		if len(uris) > 50 {
			uris = uris[:50]
		}
		if len(uris) == 0 {
			return
		}
		byUri := make(map[string]*metadatapb.Track, len(uris))
		if err := fetchEntityMetadata(ctx, spc, uris, extmetadatapb.ExtensionKind_TRACK_V4, func(uri string, data *anypb.Any) {
			var tr metadatapb.Track
			if data.UnmarshalTo(&tr) == nil {
				byUri[uri] = &tr
			}
		}); err != nil {
			likedErr = err
			return
		}
		likedTracks = make([]ApiTrack, 0, len(uris))
		for _, uri := range uris {
			if tr := byUri[uri]; tr != nil {
				likedTracks = append(likedTracks, apiTrackFromProto(uri, tr, nil, imageUrl))
			}
		}
	}()
	wg.Wait()

	if profileErr != nil && libArtistsErr != nil && likedErr != nil {
		return nil, profileErr
	}

	var topArtists []ApiHomeArtist
	seenArtist := make(map[string]struct{})
	if profile != nil {
		for _, a := range profile.RecentlyPlayedArtists {
			if a.URI == "" {
				continue
			}
			if _, dup := seenArtist[a.URI]; dup {
				continue
			}
			seenArtist[a.URI] = struct{}{}
			var imgPtr *string
			if a.ImageURL != "" {
				img := a.ImageURL
				imgPtr = &img
			}
			topArtists = append(topArtists, ApiHomeArtist{
				Uri:       a.URI,
				Name:      a.Name,
				Followers: a.FollowersCount,
				ImageUrl:  imgPtr,
			})
		}
	}
	if len(topArtists) < 10 && libArtists != nil {
		for _, a := range libArtists.Items {
			if a.Uri == "" {
				continue
			}
			if _, dup := seenArtist[a.Uri]; dup {
				continue
			}
			seenArtist[a.Uri] = struct{}{}
			topArtists = append(topArtists, ApiHomeArtist{
				Uri:      a.Uri,
				Name:     a.Name,
				ImageUrl: a.ImageUrl,
			})
		}
	}

	// If the account has no Liked Songs yet, populate Top Tracks from the top
	// tracks of the user's top/followed artists.
	if len(likedTracks) == 0 && len(topArtists) > 0 {
		artistUris := make([]string, 0, min(3, len(topArtists)))
		for i := 0; i < len(topArtists) && i < 3; i++ {
			artistUris = append(artistUris, topArtists[i].Uri)
		}
		var trackUris []string
		seenTrack := make(map[string]struct{})
		_ = fetchEntityMetadata(ctx, spc, artistUris, extmetadatapb.ExtensionKind_ARTIST_V4, func(_ string, data *anypb.Any) {
			var ar metadatapb.Artist
			if data.UnmarshalTo(&ar) == nil {
				for _, u := range pickArtistTopTrackUris(&ar, countryCode, 10) {
					if _, dup := seenTrack[u]; !dup {
						seenTrack[u] = struct{}{}
						trackUris = append(trackUris, u)
					}
				}
			}
		})
		if len(trackUris) > 0 {
			byUri := make(map[string]*metadatapb.Track, len(trackUris))
			_ = fetchEntityMetadata(ctx, spc, trackUris, extmetadatapb.ExtensionKind_TRACK_V4, func(uri string, data *anypb.Any) {
				var tr metadatapb.Track
				if data.UnmarshalTo(&tr) == nil {
					byUri[uri] = &tr
				}
			})
			for _, u := range trackUris {
				if tr := byUri[u]; tr != nil {
					likedTracks = append(likedTracks, apiTrackFromProto(u, tr, nil, imageUrl))
				}
			}
		}
	}

	return &ApiHomeData{
		TopTracks:  likedTracks,
		TopArtists: topArtists,
	}, nil
}

func pickArtistTopTrackUris(artist *metadatapb.Artist, countryCode string, limit int) []string {
	var selected *metadatapb.TopTracks
	for _, tt := range artist.GetTopTrack() {
		if len(tt.GetTrack()) == 0 {
			continue
		}
		if countryCode != "" && strings.EqualFold(tt.GetCountry(), countryCode) {
			selected = tt
			break
		}
		if selected == nil || tt.GetCountry() == "" || strings.EqualFold(tt.GetCountry(), "GLOBAL") {
			selected = tt
		}
	}
	if selected == nil {
		return nil
	}
	uris := make([]string, 0, min(len(selected.GetTrack()), limit))
	for _, tr := range selected.GetTrack() {
		if len(uris) >= limit {
			break
		}
		if u := gidUri(librespot.SpotifyIdTypeTrack, tr.GetGid()); u != "" {
			uris = append(uris, u)
		}
	}
	return uris
}

func pickArtistAlbumUris(artist *metadatapb.Artist, limit int) []string {
	groups := make([]*metadatapb.AlbumGroup, 0, len(artist.GetAlbumGroup())+len(artist.GetSingleGroup())+len(artist.GetCompilationGroup()))
	groups = append(groups, artist.GetAlbumGroup()...)
	groups = append(groups, artist.GetSingleGroup()...)
	groups = append(groups, artist.GetCompilationGroup()...)

	uris := make([]string, 0, min(len(groups), limit))
	seen := make(map[string]struct{}, len(groups))
	for _, grp := range groups {
		if len(uris) >= limit {
			break
		}
		for _, al := range grp.GetAlbum() {
			u := gidUri(librespot.SpotifyIdTypeAlbum, al.GetGid())
			if u == "" {
				continue
			}
			if _, dup := seen[u]; dup {
				continue
			}
			seen[u] = struct{}{}
			uris = append(uris, u)
			break
		}
	}
	return uris
}

func browseAlbumFromProto(uri string, album *metadatapb.Album, imageUrl imageUrlFunc) ApiBrowseAlbum {
	out := ApiBrowseAlbum{Uri: uri}
	if album == nil {
		return out
	}
	out.Name = album.GetName()
	for _, a := range album.GetArtist() {
		out.ArtistNames = append(out.ArtistNames, a.GetName())
		out.ArtistUris = append(out.ArtistUris, gidUri(librespot.SpotifyIdTypeArtist, a.GetGid()))
	}
	out.ReleaseDate = formatMetadataDate(album.GetDate())
	out.AlbumType = albumTypeString(album)
	for _, d := range album.GetDisc() {
		out.TotalTracks += len(d.GetTrack())
	}
	images := album.GetCover()
	if len(images) == 0 {
		images = album.GetCoverGroup().GetImage()
	}
	out.ImageUrl = imageUrl(images)
	return out
}

func apiTrackFromProto(uri string, track *metadatapb.Track, fallbackAlbum *ApiBrowseAlbum, imageUrl imageUrlFunc) ApiTrack {
	artists := make([]string, 0, len(track.GetArtist()))
	artistUris := make([]string, 0, len(track.GetArtist()))
	for _, a := range track.GetArtist() {
		artists = append(artists, a.GetName())
		artistUris = append(artistUris, gidUri(librespot.SpotifyIdTypeArtist, a.GetGid()))
	}

	albumName := track.GetAlbum().GetName()
	albumUri := gidUri(librespot.SpotifyIdTypeAlbum, track.GetAlbum().GetGid())
	images := track.GetAlbum().GetCover()
	if len(images) == 0 {
		images = track.GetAlbum().GetCoverGroup().GetImage()
	}
	coverUrl := imageUrl(images)

	if fallbackAlbum != nil {
		if albumName == "" {
			albumName = fallbackAlbum.Name
		}
		if albumUri == "" {
			albumUri = fallbackAlbum.Uri
		}
		if coverUrl == nil {
			coverUrl = fallbackAlbum.ImageUrl
		}
	}

	return ApiTrack{
		Uri:           uri,
		Name:          track.GetName(),
		ArtistNames:   artists,
		ArtistUris:    artistUris,
		AlbumName:     albumName,
		AlbumUri:      albumUri,
		AlbumCoverUrl: coverUrl,
		Duration:      int(track.GetDuration()),
		DiscNumber:    int(track.GetDiscNumber()),
		TrackNumber:   int(track.GetNumber()),
		ReleaseDate:   formatMetadataDate(track.GetAlbum().GetDate()),
	}
}

func formatMetadataDate(d *metadatapb.Date) string {
	if d == nil || d.GetYear() == 0 {
		return ""
	}
	if d.GetMonth() > 0 && d.GetDay() > 0 {
		return fmt.Sprintf("%04d-%02d-%02d", d.GetYear(), d.GetMonth(), d.GetDay())
	}
	if d.GetMonth() > 0 {
		return fmt.Sprintf("%04d-%02d", d.GetYear(), d.GetMonth())
	}
	return fmt.Sprintf("%04d", d.GetYear())
}

func albumTypeString(album *metadatapb.Album) string {
	if s := strings.TrimSpace(album.GetTypeStr()); s != "" {
		return strings.ToLower(s)
	}
	switch album.GetType() {
	case metadatapb.Album_ALBUM:
		return "album"
	case metadatapb.Album_SINGLE:
		return "single"
	case metadatapb.Album_COMPILATION:
		return "compilation"
	case metadatapb.Album_EP:
		return "ep"
	default:
		return ""
	}
}
