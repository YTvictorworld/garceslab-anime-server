package autoselect

// Remakes are anime too (same sources, same episode length): only the year and AniList's
// relations tell "Hunter x Hunter (1999)" from the 2011 series. A year before a series' start
// is accepted only when it is the start year of an earlier season (PREQUEL/PARENT chain).

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/releases/application/trackprobe"
	"seanime/internal/util"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// relationsAnilist answers CompleteAnimeByID from a fixed set of entries (AniList data checked on
// 2026-12-02), or fails.
type relationsAnilist struct {
	anilist.AnilistClient
	entries map[int]*anilist.CompleteAnime
	err     error
	delay   time.Duration
	mu      sync.Mutex
	calls   []int
}

func (c *relationsAnilist) CompleteAnimeByID(ctx context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	c.mu.Lock()
	c.calls = append(c.calls, *id)
	c.mu.Unlock()
	if c.delay > 0 {
		select {
		case <-time.After(c.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if c.err != nil {
		return nil, c.err
	}
	m, ok := c.entries[*id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &anilist.CompleteAnimeByID{Media: m}, nil
}

type relationsPlatform struct {
	platform.Platform
	client anilist.AnilistClient
}

func (p *relationsPlatform) GetAnilistClient() anilist.AnilistClient { return p.client }

type rel struct {
	kind  anilist.MediaRelation
	id    int
	year  int
	title string
}

func entry(id int, format anilist.MediaFormat, status anilist.MediaStatus, start, end, minutes int, title string, rels ...rel) *anilist.CompleteAnime {
	m := &anilist.CompleteAnime{ID: id, IsAdult: new(false), Format: &format, Status: &status, Duration: new(minutes),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(start)},
		Title:     &anilist.CompleteAnime_Title{Romaji: new(title), UserPreferred: new(title)},
		Relations: &anilist.CompleteAnime_Relations{}}
	if end > 0 {
		m.EndDate = &anilist.CompleteAnime_EndDate{Year: new(end)}
	}
	for _, r := range rels {
		kind := r.kind
		m.Relations.Edges = append(m.Relations.Edges, &anilist.CompleteAnime_Relations_Edges{RelationType: &kind,
			Node: &anilist.BaseAnime{ID: r.id, StartDate: &anilist.BaseAnime_StartDate{Year: new(r.year)}, Title: &anilist.BaseAnime_Title{Romaji: new(r.title), UserPreferred: new(r.title)}}})
	}
	return m
}

const (
	prequel     = anilist.MediaRelationPrequel
	alternative = anilist.MediaRelationAlternative
	sideStory   = anilist.MediaRelationSideStory
)

var (
	tvFmt, finishedSt = anilist.MediaFormatTv, anilist.MediaStatusFinished
	ovaFmt            = anilist.MediaFormatOva
)

// The entries and relations of AniList (2026-12-02).
func franchiseEntries() map[int]*anilist.CompleteAnime {
	all := []*anilist.CompleteAnime{
		entry(11061, tvFmt, finishedSt, 2011, 2014, 23, "HUNTER×HUNTER (2011)", rel{sideStory, 13271, 2013, "HUNTER×HUNTER: Phantom Rouge"}, rel{alternative, 136, 1999, "HUNTER×HUNTER"}, rel{alternative, 137, 2002, "HUNTER×HUNTER OVA"}),
		entry(136, tvFmt, finishedSt, 1999, 2001, 23, "HUNTER×HUNTER", rel{alternative, 11061, 2011, "HUNTER×HUNTER (2011)"}),
		entry(5114, tvFmt, finishedSt, 2009, 2010, 24, "Hagane no Renkinjutsushi: FULLMETAL ALCHEMIST", rel{sideStory, 9135, 2011, "Hagane no Renkinjutsushi: Milos no Seinaru Hoshi"}, rel{alternative, 121, 2003, "Hagane no Renkinjutsushi"}),
		entry(777, ovaFmt, finishedSt, 2006, 2012, 50, "HELLSING OVA", rel{prequel, 11077, 2011, "HELLSING: THE DAWN"}, rel{alternative, 270, 2001, "HELLSING"}),
		entry(11077, anilist.MediaFormatSpecial, finishedSt, 2011, 2012, 9, "HELLSING: THE DAWN"),
		entry(177937, tvFmt, finishedSt, 2025, 2025, 24, "SPY×FAMILY Season 3", rel{prequel, 158927, 2023, "SPY×FAMILY Season 2"}),
		entry(158927, tvFmt, finishedSt, 2023, 2023, 24, "SPY×FAMILY Season 2", rel{prequel, 142838, 2022, "SPY×FAMILY Part 2"}),
		entry(142838, tvFmt, finishedSt, 2022, 2022, 24, "SPY×FAMILY Part 2", rel{prequel, 140960, 2022, "SPY×FAMILY"}),
		entry(140960, tvFmt, finishedSt, 2022, 2022, 24, "SPY×FAMILY"),
		entry(169755, tvFmt, finishedSt, 2024, 2024, 24, "BLEACH: Sennen Kessen-hen - Soukoku-tan", rel{prequel, 159322, 2023, "BLEACH: Sennen Kessen-hen - Ketsubetsu-tan"}),
		entry(159322, tvFmt, finishedSt, 2023, 2023, 24, "BLEACH: Sennen Kessen-hen - Ketsubetsu-tan", rel{prequel, 116674, 2022, "BLEACH: Sennen Kessen-hen"}),
		entry(116674, tvFmt, finishedSt, 2022, 2022, 24, "BLEACH: Sennen Kessen-hen", rel{prequel, 269, 2004, "BLEACH"}),
		entry(269, tvFmt, finishedSt, 2004, 2012, 24, "BLEACH"),
	}
	m := map[int]*anilist.CompleteAnime{}
	for _, e := range all {
		m[e.ID] = e
	}
	return m
}

func resetFranchiseCache() {
	franchiseCache.Lock()
	franchiseCache.m = map[int]franchiseEntry{}
	franchiseCache.Unlock()
}

// franchiseVerdict judges one release name for an entry, as FindBestTorrent wires the check.
func franchiseVerdict(t *testing.T, client anilist.AnilistClient, media *anilist.CompleteAnime, tor hibiketorrent.AnimeTorrent) (identity, string, string) {
	t.Helper()
	resetFranchiseCache()
	buf := &logBuffer{}
	logger := zerolog.New(buf)
	s := New(&NewAutoSelectOptions{Logger: &logger, Platform: util.NewRef[platform.Platform](&relationsPlatform{client: client})})
	c := newIdentityCheck(newWorkRef(media, 1), nil)
	c.franchise = func() (*franchise, error) { return s.loadFranchise(context.Background(), media) }
	c.logger = &logger
	v, why := c.verdict(&tor)
	return v, why, buf.String()
}

func TestIdentity_RemakesAndFranchiseYears(t *testing.T) {
	entries := franchiseEntries()
	client := &relationsAnilist{entries: entries}
	tests := []struct {
		name  string
		media int
		tor   hibiketorrent.AnimeTorrent
		want  identity
		why   string
	}{
		{"HxH 2011 entry, the 1999 series' name", 11061, hibiketorrent.AnimeTorrent{Name: "[Exiled-Destiny] Hunter x Hunter (1999) - 001 [DVD 480p].mkv"}, identityRejected, `year 1999 is "HUNTER×HUNTER" (1999), another version of this anime`},
		{"HxH 2011 entry, the 1999 series from Nyaa: the year beats the source", 11061, hibiketorrent.AnimeTorrent{Name: "Hunter x Hunter (1999) - 001 [DVD 480p].mkv", Indexer: "NyaaSi"}, identityRejected, "another version"},
		{"HxH 2011 entry, its own name", 11061, hibiketorrent.AnimeTorrent{Name: "Hunter x Hunter (2011) - 001 [BD 1080p].mkv"}, identityUnknown, ""},
		{"HxH 2011 entry, its own name from Nyaa", 11061, hibiketorrent.AnimeTorrent{Name: "Hunter x Hunter (2011) - 001 [BD 1080p].mkv", Indexer: "Nyaa"}, identityConfirmed, ""},
		{"FMA Brotherhood, the 2003 series' name", 5114, hibiketorrent.AnimeTorrent{Name: "Fullmetal Alchemist (2003) - 01 - To Challenge the Sun [DVD].mkv"}, identityRejected, `year 2003 is "Hagane no Renkinjutsushi" (2003)`},
		{"FMA Brotherhood, its own year", 5114, hibiketorrent.AnimeTorrent{Name: "Fullmetal Alchemist Brotherhood (2009) - 01 [BD 1080p].mkv"}, identityConfirmed, ""},
		{"Hellsing Ultimate, the 2001 TV series' name", 777, hibiketorrent.AnimeTorrent{Name: "Hellsing (2001) - 01 [DVD].mkv"}, identityRejected, "another version"},
		{"Spy x Family S3 named with 2022 (prequel chain)", 177937, hibiketorrent.AnimeTorrent{Name: "Spy x Family (2022) - S03E01 - Mission 38 [WEBDL-1080p].mkv"}, identityUnknown, ""},
		{"Bleach TYBW part 3 named with 2004 (prequel chain)", 169755, hibiketorrent.AnimeTorrent{Name: "Bleach (2004) - S17E14 - The Last 9 Days [Bluray-1080p].mkv"}, identityUnknown, ""},
		{"Bleach TYBW part 3, a year that is no earlier season", 169755, hibiketorrent.AnimeTorrent{Name: "Bleach (2015) - S17E14 [1080p].mkv"}, identityRejected, "not a year of its earlier seasons"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, why, _ := franchiseVerdict(t, client, entries[tc.media], tc.tor)
			assert.Equal(t, tc.want.String(), v.String(), why)
			assert.Contains(t, why, tc.why)
		})
	}
}

// Relations that can't be loaded: earlier years are accepted, as before, and the log says why.
func TestIdentity_RelationsUnavailable(t *testing.T) {
	entries := franchiseEntries()
	hxh := entries[11061]
	hxh.Relations = nil // not in the media: one request, which fails
	for name, client := range map[string]*relationsAnilist{
		"error":   {entries: entries, err: errors.New("AniList is down")},
		"timeout": {entries: entries, delay: franchiseTimeout + time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			v, why, logs := franchiseVerdict(t, client, hxh, hibiketorrent.AnimeTorrent{Name: "Hunter x Hunter (1999) - 001 [DVD].mkv"})
			assert.Equal(t, identityUnknown.String(), v.String(), why)
			assert.Contains(t, logs, "Could not load the AniList relations")
			assert.Less(t, time.Since(start), franchiseTimeout+500*time.Millisecond, "within the time limit")
		})
	}
	// Spy x Family S3: the chain breaks at the second request.
	broken := &relationsAnilist{entries: map[int]*anilist.CompleteAnime{158927: entries[158927]}}
	v, why, _ := franchiseVerdict(t, broken, entries[177937], hibiketorrent.AnimeTorrent{Name: "Spy x Family (2022) - S03E01 [1080p].mkv"})
	assert.Equal(t, identityUnknown.String(), v.String(), why)
}

func TestLoadFranchise_ChainAndCache(t *testing.T) {
	resetFranchiseCache()
	entries := franchiseEntries()
	client := &relationsAnilist{entries: entries}
	s := New(&NewAutoSelectOptions{Logger: new(zerolog.Nop()), Platform: util.NewRef[platform.Platform](&relationsPlatform{client: client})})
	f, err := s.loadFranchise(context.Background(), entries[169755])
	require.NoError(t, err)
	assert.True(t, f.isFranchiseYear(2004))
	assert.True(t, f.isFranchiseYear(2022))
	assert.False(t, f.isFranchiseYear(2015))
	assert.Equal(t, []int{159322, 116674, 269}, client.calls, "one request per earlier season (the first hop comes with the media)")

	_, err = s.loadFranchise(context.Background(), entries[169755])
	require.NoError(t, err)
	assert.Len(t, client.calls, 3, "cached")

	// Only loaded when a name has an earlier year.
	resetFranchiseCache()
	client.calls = nil
	c := newIdentityCheck(newWorkRef(entries[169755], 1), nil)
	c.franchise = func() (*franchise, error) { return s.loadFranchise(context.Background(), entries[169755]) }
	c.verdict(&hibiketorrent.AnimeTorrent{Name: "[SubsPlease] Bleach - Sennen Kessen-hen - Soukoku-tan - 01 (1080p).mkv"})
	c.verdict(&hibiketorrent.AnimeTorrent{Name: "Bleach (2024) S17E01 1080p"})
	assert.Empty(t, client.calls)
}

// End to end: the 1999 Hunter x Hunter release has Spanish subtitles, comes from Nyaa and has the
// same length; for the 2011 entry it is another work.
func TestFindBestTorrent_RemakeOriginalNeverPlays(t *testing.T) {
	entries := franchiseEntries()
	old := "Hunter x Hunter (1999) - 001 - Departure x and x Friends [BD 1080p].mkv"
	remake := "Hunter x Hunter (2011) - 001 - Departure x and x Friends [BD 1080p].mkv"
	meta := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{"1": {Episode: "1", SeasonNumber: 1, EpisodeNumber: 1, AbsoluteEpisodeNumber: 1}}}
	ep := func(subs ...trackprobe.Track) *trackprobe.Tracks {
		return &trackprobe.Tracks{Audio: []trackprobe.Track{audio("jpn")}, Subtitles: subs, DurationMs: 23 * 60000}
	}
	resetFranchiseCache()
	r := &identityRun{media: entries[11061], meta: meta, episode: 1, pref: NewTrackPreference("spa, eng", "jpn", ""),
		anilist: &relationsAnilist{entries: entries}, releases: []identityRelease{
			{hash: "old", name: old, cached: true, files: singleFile(old), tracks: ep(esASS)},
			{hash: "remake", name: remake, cached: true, files: singleFile(remake), tracks: ep(enASS)},
		}}
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "remake", res.OriginalTorrent.InfoHash, r.logs.String())

	// Fullmetal Alchemist: Brotherhood vs the 2003 series.
	old = "Fullmetal Alchemist (2003) - 01 - To Challenge the Sun [BD 1080p].mkv"
	remake = "Fullmetal Alchemist Brotherhood - 01 - Fullmetal Alchemist [BD 1080p].mkv"
	resetFranchiseCache()
	r = &identityRun{media: entries[5114], meta: meta, episode: 1, pref: NewTrackPreference("spa, eng", "jpn", ""),
		anilist: &relationsAnilist{entries: entries}, releases: []identityRelease{
			{hash: "old", name: old, cached: true, files: singleFile(old), tracks: ep(esASS)},
			{hash: "remake", name: remake, cached: true, files: singleFile(remake), tracks: ep(enASS)},
		}}
	res, err = r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "remake", res.OriginalTorrent.InfoHash, r.logs.String())
}
