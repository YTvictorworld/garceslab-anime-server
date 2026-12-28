package playback

import (
	"testing"

	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/domain"

	"github.com/stretchr/testify/require"
)

// A stream start's choice reaches the playback sessions whole: the quality, the network and the
// audio track the browser asked for (plan §9.3: another track picked during direct play).
func TestChooseRequestOfAStart(t *testing.T) {
	profile := domain.ClientProfile{Preset: domain.PresetBrowser}
	queued := 0
	r := chooseRequestOf(debridstream.BrowserChoice{
		ClientID: "laptop", ViewerSessionID: "vs-1", Link: "https://x.invalid/f", Profile: profile,
		Quality: "720p", Network: "tailnet", AudioTrack: 3, AllowDirect: true, OnQueue: func(int) { queued++ },
		QualityByNetwork: map[string]string{"away": "480p"},
	})
	require.Equal(t, "laptop", r.ClientID)
	require.Equal(t, "vs-1", r.ViewerSessionID)
	require.Equal(t, "https://x.invalid/f", r.Link)
	require.Equal(t, domain.PresetBrowser, r.Profile.Preset)
	require.Equal(t, "720p", r.Quality)
	require.Equal(t, domain.NetworkTailnet, r.Network)
	require.EqualValues(t, 3, r.AudioTrack)
	require.Equal(t, map[string]string{"away": "480p"}, r.QualityByNetwork)
	require.True(t, r.AllowDirect)
	r.OnQueue(1)
	require.Equal(t, 1, queued)
}

// The hint next to the conversion limit gives what was measured on the test server: about 2 with
// translation running on the 4 GB card, 150 to 300 MB each (not "about 300", which overstated an
// encode-only session's 140 MiB), and the driver's cap of 12 sessions.
func TestConversionGuideClaimsOnlyWhatWasMeasured(t *testing.T) {
	require.Contains(t, conversionGuide, "about 2 conversions")
	require.Contains(t, conversionGuide, "150 to 300 MB")
	require.Contains(t, conversionGuide, "(12 on the test server's card)")
	require.NotContains(t, conversionGuide, "about 300 MB")
}
