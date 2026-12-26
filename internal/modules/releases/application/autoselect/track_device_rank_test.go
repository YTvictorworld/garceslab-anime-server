package autoselect

import (
	"context"
	"net/url"
	"path"
	"testing"

	releases "seanime/internal/modules/releases/contracts"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Device-aware ranking (plan #100, §6): the track probe's files ranked by how they play on the
// requesting device, then by subtitles; nothing dropped for codecs or language.

// fileTracks are made-up probe results, by the file name the fake linker's link ends with.
var fileTracks = map[string]*releases.Tracks{
	"hevc-spa.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEGH/ISO/HEVC"},
		Subtitles: []releases.Track{{Languages: []string{"es"}, CodecID: "S_TEXT/ASS", Kind: releases.KindText}}},
	"h264-spa.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEG4/ISO/AVC"},
		Subtitles: []releases.Track{{Languages: []string{"es"}, CodecID: "S_TEXT/ASS", Kind: releases.KindText}}},
	"h264-none.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEG4/ISO/AVC"}},
	"h264-eng.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEG4/ISO/AVC"},
		Subtitles: []releases.Track{{Languages: []string{"en"}, CodecID: "S_TEXT/ASS", Kind: releases.KindText}}},
	"h264-spa-pgs.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEG4/ISO/AVC"},
		Subtitles: []releases.Track{{Languages: []string{"es"}, CodecID: "S_HDMV/PGS", Kind: releases.KindImage}}},
	"h264-dts-spa.mkv": {Video: &releases.VideoTrack{CodecID: "V_MPEG4/ISO/AVC"},
		Audio:     []releases.Track{{Languages: []string{"ja"}, CodecID: "A_DTS"}},
		Subtitles: []releases.Track{{Languages: []string{"es"}, CodecID: "S_TEXT/ASS", Kind: releases.KindText}}},
}

// deviceOptions are probe options with the made-up tracks and a device that plays H.264 as it
// is, repackages DTS, and needs HEVC converted (a browser without HEVC).
func deviceOptions(t *testing.T, pf *probeFixture, files map[string]string, drawsImage bool) (*TrackProbeOptions, *fakeLinker) {
	t.Helper()
	linker := newFakeLinker(t, files)
	o := pf.options(linker, spanishSubs)
	o.Probe = func(_ context.Context, link string) (*releases.Tracks, error) {
		u, err := url.Parse(link)
		require.NoError(t, err)
		tr, ok := fileTracks[path.Base(u.Path)]
		require.True(t, ok, u.Path)
		c := *tr
		return &c, nil
	}
	o.Fit = func(tr *releases.Tracks) releases.PlaybackFit {
		switch {
		case tr.Video != nil && tr.Video.CodecID == "V_MPEGH/ISO/HEVC":
			return releases.FitConverted
		case len(tr.Audio) > 0 && tr.Audio[0].CodecID == "A_DTS":
			return releases.FitRepackaged
		}
		return releases.FitDirect
	}
	o.DrawsImageSubtitles = drawsImage
	return o, linker
}

// The name-based choice has Spanish but needs its video converted here: the search goes on, and a
// release with Spanish that plays as it is wins.
func TestDeviceRank_ConversionDoesntEndTheSearch(t *testing.T) {
	pf := newProbeFixture(
		[2]string{"aaa", "[Judas] Show - 01 [1080p][HEVC].mkv"},
		[2]string{"bbb", "[Erai-raws] Show - 01 [1080p].mkv"},
	)
	o, linker := deviceOptions(t, pf, map[string]string{"aaa": "hevc-spa.mkv", "bbb": "h264-spa.mkv"}, false)
	s, logs := newLoggedAutoSelect()
	res := pf.run(s, o)
	require.NotNil(t, res)
	assert.Equal(t, "bbb", res.OriginalTorrent.InfoHash)
	assert.Equal(t, 2, linker.callCount(), "a converted file with the language doesn't stop the search")
	assert.Contains(t, logs.String(), "needs conversion")
	assert.Contains(t, logs.String(), "plays as it is")
}

// A file that plays here without subtitles beats one with Spanish that needs a conversion slot,
// and a repackaged one is in the same group as a direct one (DTS repackaged, Spanish, beats
// direct without subtitles).
func TestDeviceRank_PlaysHereFirstThenSubtitles(t *testing.T) {
	pf := newProbeFixture(
		[2]string{"aaa", "[Judas] Show - 01 [1080p][HEVC].mkv"},
		[2]string{"bbb", "[Group] Show - 01 [1080p].mkv"},
	)
	o, _ := deviceOptions(t, pf, map[string]string{"aaa": "hevc-spa.mkv", "bbb": "h264-none.mkv"}, false)
	s, _ := newLoggedAutoSelect()
	assert.Equal(t, "bbb", pf.run(s, o).OriginalTorrent.InfoHash, "plays here beats a conversion, whatever the subtitles")

	pf = newProbeFixture(
		[2]string{"aaa", "[Group] Show - 01 [1080p].mkv"},
		[2]string{"bbb", "[BD] Show - 01 [1080p][DTS].mkv"},
	)
	o, _ = deviceOptions(t, pf, map[string]string{"aaa": "h264-none.mkv", "bbb": "h264-dts-spa.mkv"}, false)
	assert.Equal(t, "bbb", pf.run(s, o).OriginalTorrent.InfoHash, "repackaging is as cheap as direct: subtitles decide")
}

// Subtitles by device: the TV needs Spanish PGS recognised first, so an English text track
// (translated) ranks above it; a browser draws the PGS itself, so it ranks first there.
func TestDeviceRank_ImageSubtitlesPerDevice(t *testing.T) {
	files := map[string]string{"aaa": "h264-eng.mkv", "bbb": "h264-spa-pgs.mkv"}
	run := func(drawsImage bool) string {
		pf := newProbeFixture(
			[2]string{"aaa", "[SubsPlease] Show - 01 (1080p).mkv"},
			[2]string{"bbb", "[BD] Show - 01 [1080p].mkv"},
		)
		o, _ := deviceOptions(t, pf, files, drawsImage)
		s, _ := newLoggedAutoSelect()
		return pf.run(s, o).OriginalTorrent.InfoHash
	}
	assert.Equal(t, "aaa", run(false), "TV: English text (translated) over Spanish PGS (OCR)")
	assert.Equal(t, "bbb", run(true), "browser: Spanish PGS drawn as it is")
}

// Without device ranking (no Fit) the order is as before: the subtitles and the name-based order.
func TestDeviceRank_WithoutADevice(t *testing.T) {
	pf := newProbeFixture(
		[2]string{"aaa", "[Judas] Show - 01 [1080p][HEVC].mkv"},
		[2]string{"bbb", "[Group] Show - 01 [1080p].mkv"},
	)
	o, linker := deviceOptions(t, pf, map[string]string{"aaa": "hevc-spa.mkv", "bbb": "h264-none.mkv"}, false)
	o.Fit = nil
	s, _ := newLoggedAutoSelect()
	assert.Equal(t, "aaa", pf.run(s, o).OriginalTorrent.InfoHash)
	assert.Equal(t, 1, linker.callCount(), "the first preferred language ends the search, as before")
}

// memCache is a probe cache in memory that counts its writes.
type memCache struct {
	entries map[string]*releases.Tracks
	puts    int
}

func (m *memCache) Get(key string) (*releases.Tracks, bool) { t, ok := m.entries[key]; return t, ok }
func (m *memCache) Put(key string, t *releases.Tracks) error {
	m.entries[key] = t
	m.puts++
	return nil
}

// A cache entry older than v4 (no video track) is read again when the ranking needs the device
// fit, and the new result replaces it (step 14 review). Before, such hits stayed "fit unknown" for
// their whole 180-day life: they never ended the search early.
func TestDeviceRank_OldCacheEntriesAreProbedAgain(t *testing.T) {
	pf := newProbeFixture([2]string{"aaa", "[Erai-raws] Show - 01 [1080p].mkv"})
	o, linker := deviceOptions(t, pf, map[string]string{"aaa": "h264-spa.mkv"}, false)
	key := "fake|aaa|/aaa/ep01.mkv"
	old := *fileTracks["h264-spa.mkv"]
	old.Video, old.VideoUnknown = nil, true
	cache := &memCache{entries: map[string]*releases.Tracks{key: &old}}
	o.Cache = cache
	s, logs := newLoggedAutoSelect()
	require.Equal(t, "aaa", pf.run(s, o).OriginalTorrent.InfoHash)
	assert.Equal(t, 1, linker.callCount(), "the header is read again")
	assert.Equal(t, 1, cache.puts, "and replaces the old entry")
	assert.NotNil(t, cache.entries[key].Video)
	assert.Contains(t, logs.String(), "plays as it is")

	// Without device ranking the old entry is enough, as before.
	o.Fit = nil
	cache.entries[key] = &old
	_ = pf.run(s, o)
	assert.Equal(t, 1, linker.callCount(), "no device ranking: the cache hit is used")
}

// A confirmed first-language release that needs a conversion doesn't end the search within the
// base budget, but no extra candidates are probed for it (step 14 review): when nothing plays here
// (HEVC only in a browser without HEVC) the search doesn't always run its extension too.
func TestDeviceRank_NoExtensionWhenTheLanguageWasFound(t *testing.T) {
	pf := newProbeFixture(
		[2]string{"aaa", "[Judas] Show - 01 [1080p][HEVC].mkv"},
		[2]string{"bbb", "[Other] Show - 01 [1080p][HEVC].mkv"},
		[2]string{"ccc", "[Third] Show - 01 [1080p][HEVC].mkv"},
	)
	o, linker := deviceOptions(t, pf, map[string]string{"aaa": "hevc-spa.mkv", "bbb": "hevc-spa.mkv", "ccc": "hevc-spa.mkv"}, false)
	o.TopN = 1
	o.ExtraCandidates = 2
	s, _ := newLoggedAutoSelect()
	assert.Equal(t, "aaa", pf.run(s, o).OriginalTorrent.InfoHash)
	assert.Equal(t, 1, linker.callCount(), "the base budget's one candidate, no extension")
}
