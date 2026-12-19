//go:build test_unit

package daemon

import (
	"testing"

	metadatapb "github.com/devgianlu/go-librespot/proto/spotify/metadata"
	"google.golang.org/protobuf/proto"
)

func TestFormatMetadataDate(t *testing.T) {
	cases := []struct {
		date *metadatapb.Date
		want string
	}{
		{nil, ""},
		{&metadatapb.Date{}, ""},
		{&metadatapb.Date{Year: proto.Int32(2024)}, "2024"},
		{&metadatapb.Date{Year: proto.Int32(2024), Month: proto.Int32(5)}, "2024-05"},
		{&metadatapb.Date{Year: proto.Int32(2024), Month: proto.Int32(5), Day: proto.Int32(9)}, "2024-05-09"},
	}
	for _, tc := range cases {
		if got := formatMetadataDate(tc.date); got != tc.want {
			t.Errorf("formatMetadataDate(%v) = %q, want %q", tc.date, got, tc.want)
		}
	}
}

func TestPickArtistTopTrackUris(t *testing.T) {
	gidA := make([]byte, 16)
	gidA[15] = 1
	gidB := make([]byte, 16)
	gidB[15] = 2

	artist := &metadatapb.Artist{
		TopTrack: []*metadatapb.TopTracks{
			{Country: proto.String("US"), Track: []*metadatapb.Track{{Gid: gidA}}},
			{Country: proto.String("BR"), Track: []*metadatapb.Track{{Gid: gidB}}},
		},
	}

	gotBR := pickArtistTopTrackUris(artist, "br", 10)
	if len(gotBR) != 1 || gotBR[0] != gidUri("track", gidB) {
		t.Fatalf("pickArtistTopTrackUris(BR) = %v", gotBR)
	}

	gotFallback := pickArtistTopTrackUris(artist, "JP", 10)
	if len(gotFallback) != 1 || gotFallback[0] != gidUri("track", gidA) {
		t.Fatalf("pickArtistTopTrackUris(JP fallback) = %v", gotFallback)
	}
}

func TestBrowseAlbumAndTrackFallback(t *testing.T) {
	cover := "https://i.scdn.co/image/abc"
	imgFn := func(_ []*metadatapb.Image) *string { return &cover }

	albumProto := &metadatapb.Album{
		Name: proto.String("Legacy of Kings"),
		Type: metadatapb.Album_ALBUM.Enum(),
		Date: &metadatapb.Date{Year: proto.Int32(1998), Month: proto.Int32(9), Day: proto.Int32(28)},
		Artist: []*metadatapb.Artist{
			{Name: proto.String("HammerFall")},
		},
		Disc: []*metadatapb.Disc{
			{Track: []*metadatapb.Track{{}, {}}},
		},
	}

	album := browseAlbumFromProto("spotify:album:123", albumProto, imgFn)
	if album.Name != "Legacy of Kings" || album.AlbumType != "album" || album.ReleaseDate != "1998-09-28" || album.TotalTracks != 2 {
		t.Fatalf("unexpected album: %+v", album)
	}

	trackProto := &metadatapb.Track{
		Name:     proto.String("Heeding the Call"),
		Duration: proto.Int32(270000),
		Number:   proto.Int32(1),
		Artist:   []*metadatapb.Artist{{Name: proto.String("HammerFall")}},
	}
	nilImg := func(_ []*metadatapb.Image) *string { return nil }
	tr := apiTrackFromProto("spotify:track:456", trackProto, &album, nilImg)
	if tr.AlbumName != "Legacy of Kings" || tr.AlbumUri != "spotify:album:123" || tr.AlbumCoverUrl == nil || *tr.AlbumCoverUrl != cover {
		t.Fatalf("track did not inherit album fallback: %+v", tr)
	}
}
