package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func tierNames(tiers []Tier) []Quality {
	var out []Quality
	for _, t := range tiers {
		out = append(out, t.Quality)
	}
	return out
}

func TestOfferedTiers(t *testing.T) {
	browser := ClientProfile{}
	tv := LGWebOSProfile("")
	small := ClientProfile{MaxHeight: 720}
	cases := []struct {
		name string
		w, h int
		p    ClientProfile
		want []Quality
	}{
		{"1080p", 1920, 1080, browser, []Quality{Quality1080p, Quality720p, Quality480p}},
		{"1080p in cinema shape (1920×800)", 1920, 800, browser, []Quality{Quality1080p, Quality720p, Quality480p}},
		{"4:3 1440×1080", 1440, 1080, browser, []Quality{Quality1080p, Quality720p, Quality480p}},
		{"2160p, never more than three", 3840, 2160, tv, []Quality{Quality1080p, Quality720p, Quality480p}},
		{"720p", 1280, 720, browser, []Quality{Quality720p, Quality480p}},
		{"576p DVD", 720, 576, browser, []Quality{Quality480p}},
		{"480p", 854, 480, browser, []Quality{Quality480p}},
		{"360p: none", 640, 360, browser, nil},
		{"1080p on a device that shows 720p", 1920, 1080, small, []Quality{Quality720p, Quality480p}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := OfferedTiers(&VideoStream{Width: c.w, Height: c.h}, c.p)
			require.Equal(t, c.want, tierNames(got))
			require.LessOrEqual(t, len(got), MaxTiers)
		})
	}
	require.Nil(t, OfferedTiers(nil, browser))

	// The plan's bitrates (§4.2).
	require.Equal(t, []Tier{
		{Quality: Quality1080p, Width: 1920, Height: 1080, VideoKbps: 6000, MaxKbps: 6600},
		{Quality: Quality720p, Width: 1280, Height: 720, VideoKbps: 3000, MaxKbps: 3300},
		{Quality: Quality480p, Width: 854, Height: 480, VideoKbps: 1200, MaxKbps: 1400},
	}, OfferedTiers(&VideoStream{Width: 1920, Height: 1080}, browser))
}

func TestOriginalSizeTier(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		p    ClientProfile
		want Tier
	}{
		{"1080p", 1920, 1080, ClientProfile{}, Tier{QualityOriginal, 1920, 1080, 6000, 6600}},
		{"720p", 1280, 720, ClientProfile{}, Tier{QualityOriginal, 1280, 720, 3000, 3300}},
		{"360p", 640, 360, ClientProfile{}, Tier{QualityOriginal, 640, 360, 1200, 1400}},
		{"1440p", 2560, 1440, ClientProfile{}, Tier{QualityOriginal, 2560, 1440, 10000, 11000}},
		{"2160p on the TV", 3840, 2160, LGWebOSProfile(""), Tier{QualityOriginal, 3840, 2160, 16000, 17600}},
		{"2160p shrunk to 1080p", 3840, 2160, ClientProfile{MaxHeight: 1080}, Tier{QualityOriginal, 1920, 1080, 6000, 6600}},
		{"odd size rounded down to even", 853, 481, ClientProfile{}, Tier{QualityOriginal, 852, 480, 1200, 1400}},
		{"shrunk to an odd width (wider than the 720p box)", 1998, 1080, ClientProfile{MaxHeight: 720}, Tier{QualityOriginal, 1332, 720, 6000, 6600}},
		{"larger than any box", 7680, 4320, ClientProfile{}, Tier{QualityOriginal, 7680, 4320, 16000, 17600}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, originalSizeTier(&VideoStream{Width: c.w, Height: c.h}, c.p))
		})
	}
}

func TestStartTier(t *testing.T) {
	tiers := OfferedTiers(&VideoStream{Width: 1920, Height: 1080}, ClientProfile{})
	cases := []struct {
		bandwidth, audio int
		want             Quality
	}{
		{0, 128, Quality1080p},     // unknown: the best, hls.js corrects it
		{20000, 128, Quality1080p}, // plenty
		{6728, 128, Quality1080p},  // exactly 6600 + 128
		{6727, 128, Quality720p},
		{3800, 128, Quality720p}, // the owner's measured upload away from home
		{3800, 640, Quality480p}, // 5.1 copied audio doesn't leave room for 720p
		{1000, 128, Quality480p}, // nothing fits: the lowest
	}
	for _, c := range cases {
		require.Equal(t, c.want, startTier(tiers, c.bandwidth, c.audio), "%d kbps + %d", c.bandwidth, c.audio)
	}
	require.Equal(t, Quality(""), startTier(nil, 3800, 128))
}
