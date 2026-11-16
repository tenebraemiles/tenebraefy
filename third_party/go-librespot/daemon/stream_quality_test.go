//go:build test_unit

package daemon

import (
	"encoding/xml"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamQualityReportsAccount(t *testing.T) {
	p := newTestAppPlayer(t)
	p.app.cfg = &Config{}
	p.app.bitrate.Store(160)

	quality := p.handleGetStreamQuality()
	require.Equal(t, 160, quality.Bitrate)
	require.Empty(t, quality.AccountType, "Spotify has not reported the product yet")
	require.False(t, quality.FlacSupported)

	var prod ProductInfo
	prod.Products = append(prod.Products, struct {
		XMLName      xml.Name `xml:"product"`
		Type         string   `xml:"type"`
		HeadFilesUrl string   `xml:"head-files-url"`
		ImageUrl     string   `xml:"image-url"`
	}{Type: "premium"})
	p.prodInfo = &prod
	require.Equal(t, "premium", p.handleGetStreamQuality().AccountType)
}

func TestSetStreamQuality(t *testing.T) {
	p := newTestAppPlayer(t)
	p.app.bitrate.Store(160)

	require.NoError(t, p.handleSetStreamQuality(320))
	require.EqualValues(t, 320, p.app.bitrate.Load())

	require.ErrorIs(t, p.handleSetStreamQuality(128), ErrBadRequest)
	require.EqualValues(t, 320, p.app.bitrate.Load(), "an unknown bitrate is rejected")
}
