package autoselect

// "Is it the same work?" (identity.go): an anime and a same-named live action (Yu Yu Hakusho 1992
// vs the 2023 Netflix series, One Piece, Fullmetal Alchemist, Ghost in the Shell) must never be
// mixed up by auto-select, whatever the subtitle languages.

import (
	"context"
	"fmt"
	releases "seanime/internal/modules/releases/contracts"
	"strconv"
	"strings"
	"testing"
	"time"

	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/releases/application/trackprobe"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AniList data (checked against AniList on 2026-12-02).

func yuYuHakushoMedia() *anilist.CompleteAnime {
	tv, finished := anilist.MediaFormatTv, anilist.MediaStatusFinished
	return &anilist.CompleteAnime{
		ID: 392, IsAdult: new(false), Format: &tv, Status: &finished, Episodes: new(112), Duration: new(24),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(1992)}, EndDate: &anilist.CompleteAnime_EndDate{Year: new(1995)},
		Title: &anilist.CompleteAnime_Title{Romaji: new("Yuu☆Yuu☆Hakusho"), English: new("Yu Yu Hakusho: Ghostfiles")},
	}
}

func onePieceMedia() *anilist.CompleteAnime {
	tv, releasing := anilist.MediaFormatTv, anilist.MediaStatusReleasing
	return &anilist.CompleteAnime{
		ID: 21, IsAdult: new(false), Format: &tv, Status: &releasing, Duration: new(24),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(1999)},
		Title:     &anilist.CompleteAnime_Title{Romaji: new("ONE PIECE"), English: new("ONE PIECE")},
	}
}

func movieMedia(id, year, minutes int, romaji, english string) *anilist.CompleteAnime {
	movie, finished := anilist.MediaFormatMovie, anilist.MediaStatusFinished
	return &anilist.CompleteAnime{
		ID: id, IsAdult: new(false), Format: &movie, Status: &finished, Episodes: new(1), Duration: new(minutes),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(year)},
		Title:     &anilist.CompleteAnime_Title{Romaji: new(romaji), English: new(english)},
	}
}

// AniList 9135 (2011, 110 min) and 43 (1995, 83 min).
func fmaMilosMedia() *anilist.CompleteAnime {
	return movieMedia(9135, 2011, 110, "Hagane no Renkinjutsushi: Milos no Seinaru Hoshi", "Fullmetal Alchemist: The Sacred Star of Milos")
}

func ghostInTheShellMedia() *anilist.CompleteAnime {
	return movieMedia(43, 1995, 83, "GHOST IN THE SHELL: Koukaku Kidoutai", "Ghost in the Shell")
}

// yuYuHakushoMetadata: 112 episodes in the four arcs' seasons (25, 41, 28, 18).
func yuYuHakushoMetadata() *metadata.AnimeMetadata {
	m := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{}, EpisodeCount: 112}
	abs := 0
	for season, n := range []int{25, 41, 28, 18} {
		for ep := 1; ep <= n; ep++ {
			abs++
			m.Episodes[strconv.Itoa(abs)] = &metadata.EpisodeMetadata{
				Episode: strconv.Itoa(abs), SeasonNumber: season + 1, EpisodeNumber: ep, AbsoluteEpisodeNumber: abs,
			}
		}
	}
	return m
}

// The release names of the bug report (AIOStreams → Comet, IMDb tt0185133, 2026-12-02).
const (
	yyhB0NES       = "Yu Yu Hakusho (1992) - S01E01 (001) 1080p.Bluray.AV1.Opus.5.1.Dual Audio-B0NES.mkv"
	yyhSonarr      = "Yu Yu Hakusho - S01E01 - Surprised to be Dead - [Bluray-1080p x265] [AAC 2.0].mkv"
	yyhBlackRabbit = "Yu Yu Hakusho (1992) - S01E01 - Surprised to be Dead [Bluray-1080p][Opus 2.0][AV1]-BlackRabbit.mkv"
	yyhKitsune     = "Yu Yu Hakusho S01E01 Surprised to be Dead 1080p CR WEB-DL DUAL DDP2 0 H 264-Kitsune.mkv"
	yyhMe7alh01    = "Yu.Yu.Hakusho.S01e01.Ita.Eng.Spa.Jap.1080p.h265.10bit.SubS-Me7alh.mkv" // live action
	yyhChotab      = "Yu Yu Hakusho S01E01 Surprised to be Dead 720p BluRay FLAC 2.0 x264-Chotab.mkv"
	yyhMIRCrew     = "Yu Yu Hakusho S01e01-05 [720p Ita Eng Spa Jap SubS] byMe7alh [MIRCrew]" // live-action pack
	yyhItalianPack = "Yu Yu Hakusho S01e001-112 [H264: Ita Aac] Completa: 2 DVD5"             // anime, Italian audio
	yyhMe7alh03    = "Yu.Yu.Hakusho.S01e03.Ita.Eng.Spa.Jap.1080p.h265.10bit.SubS-Me7alh.mkv"  // live action
)

func TestIdentity_NameAndSourceVerdicts(t *testing.T) {
	yyh := yuYuHakushoMedia()
	tests := []struct {
		name  string
		media *anilist.CompleteAnime
		ep    int
		t     hibiketorrent.AnimeTorrent
		want  identity
	}{
		// Yu Yu Hakusho, names only (the extension as installed today passes no indexer).
		{"YYH: B0NES, year 1992", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhB0NES}, identityConfirmed},
		{"YYH: BlackRabbit, year 1992", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhBlackRabbit}, identityConfirmed},
		{"YYH: Kitsune, CR WEB-DL", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhKitsune}, identityConfirmed},
		{"YYH: Chotab, nothing in the name", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhChotab}, identityUnknown},
		{"YYH: Sonarr name without year", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhSonarr}, identityUnknown},
		{"YYH: Me7alh live action, nothing in the name", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhMe7alh01}, identityUnknown},
		{"YYH: MIRCrew 5-episode pack of a 112-episode show", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhMIRCrew, IsBatch: true}, identitySuspicious},
		{"YYH: Italian complete pack 1-112", yyh, 3, hibiketorrent.AnimeTorrent{Name: yyhItalianPack, IsBatch: true}, identityUnknown},
		{"YYH: a pack the size of a season (Dark Tournament, 41)", yyh, 30, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho S02E01-41 1080p", IsBatch: true}, identityUnknown},
		// Sources (a patched extension passes them).
		{"YYH: Chotab from Nyaa", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhChotab, Indexer: "Nyaa"}, identityConfirmed},
		{"YYH: B0NES from Torrentio|NyaaSi", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhB0NES, Indexer: "Torrentio|NyaaSi"}, identityConfirmed},
		{"YYH: BlackRabbit from nekoBT", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhBlackRabbit, Indexer: "StremThru|nekoBT"}, identityConfirmed},
		{"YYH: Knaben aggregator with Crunchyroll as service", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho S01E01 1080p", Indexer: "StremThru|Knaben", Network: "Crunchyroll"}, identityConfirmed},
		{"YYH: Me7alh from ilCorSaRoNeRo (general tracker)", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhMe7alh01, Indexer: "Torrentio|ilCorSaRoNeRo"}, identityUnknown},
		{"YYH: Italian pack from MagnetDL (general tracker)", yyh, 3, hibiketorrent.AnimeTorrent{Name: yyhItalianPack, Indexer: "Torrentio|MagnetDL", IsBatch: true}, identityUnknown},
		{"YYH: seanime's nyaa provider", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhChotab, Provider: "nyaa"}, identityConfirmed},
		// Lengths from the provider (⏱️).
		{"YYH: provider length 23:39 fits", yyh, 3, hibiketorrent.AnimeTorrent{Name: yyhChotab, InfoHash: "a", DurationMs: 1_419_000}, identityConfirmed},
		{"YYH: provider length 50 min on episode 3", yyh, 3, hibiketorrent.AnimeTorrent{Name: yyhMe7alh03, InfoHash: "b", DurationMs: 3_000_000}, identityRejected},
		{"YYH: 50 min on Nyaa, episode 3: still rejected", yyh, 3, hibiketorrent.AnimeTorrent{Name: yyhMe7alh03, InfoHash: "b", Indexer: "Nyaa", DurationMs: 3_000_000}, identityRejected},
		{"YYH: 50 min on episode 1, nothing fits: a double-length premiere?", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhMe7alh01, InfoHash: "b", DurationMs: 3_000_000}, identityUnknown},
		{"YYH: 50 min on episode 1 from Nyaa: a long premiere", yyh, 1, hibiketorrent.AnimeTorrent{Name: yyhChotab, InfoHash: "b", Indexer: "Nyaa", DurationMs: 3_000_000}, identityConfirmed},
		// Name hints and years.
		{"live-action words", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho Live Action S01E01 1080p"}, identityRejected},
		{"live-action words beat a trusted source", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu.Yu.Hakusho.Live-Action.S01E01.1080p", Indexer: "Nyaa"}, identityRejected},
		{"JDrama", yyh, 1, hibiketorrent.AnimeTorrent{Name: "[JDrama] Yu Yu Hakusho - 01"}, identityRejected},
		{"(Drama)", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho (Drama) E01 1080p"}, identityRejected},
		{"Dorama", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho Dorama 01 720p"}, identityRejected},
		{"year of the live action", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu.Yu.Hakusho.2023.S01E01.1080p.NF.WEB-DL.mkv"}, identityRejected},
		{"year 1993 (±1)", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho (1993) S01E01"}, identityConfirmed},
		{"a year in the episode title says nothing", yyh, 1, hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho - S01E01 - Back in 2023 [1080p]"}, identityUnknown},
		// One Piece (1999 anime, still airing) vs the 2023 Netflix series: 2023 is inside the
		// anime's run, so the year says nothing; the length (~60 min) rejects it.
		{"One Piece: Netflix live action, year inside the run", onePieceMedia(), 1, hibiketorrent.AnimeTorrent{Name: "One.Piece.2023.S01E01.ROMANCE.DAWN.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-FLUX.mkv"}, identityUnknown},
		{"One Piece: Netflix live action, Sonarr name", onePieceMedia(), 1, hibiketorrent.AnimeTorrent{Name: "One Piece (2023) - S01E01 - Romance Dawn [NF WEBDL-1080p].mkv"}, identityUnknown},
		{"One Piece: Netflix live action, 61 min", onePieceMedia(), 5, hibiketorrent.AnimeTorrent{Name: "One.Piece.2023.S01E05.1080p.NF.WEB-DL.mkv", InfoHash: "nf", DurationMs: 61 * 60000}, identityRejected},
		{"One Piece: anime, absolute number", onePieceMedia(), 1100, hibiketorrent.AnimeTorrent{Name: "[SubsPlease] One Piece - 1100 (1080p) [ABCD1234].mkv"}, identityUnknown},
		{"One Piece: anime with year", onePieceMedia(), 1, hibiketorrent.AnimeTorrent{Name: "One Piece (1999) - S01E01 - I'm Luffy! [Bluray-1080p].mkv"}, identityConfirmed},
		// Movies: the year is the signal, never the length.
		{"FMA Milos vs the 2017 live-action film", fmaMilosMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Fullmetal.Alchemist.2017.1080p.NF.WEB-DL.DDP5.1.x264-NTG.mkv"}, identityRejected},
		{"FMA Milos, its own year", fmaMilosMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Fullmetal Alchemist The Sacred Star of Milos (2011) [BD 1080p]"}, identityConfirmed},
		{"FMA Milos, no year", fmaMilosMedia(), 1, hibiketorrent.AnimeTorrent{Name: "[Group] Fullmetal Alchemist - The Sacred Star of Milos [1080p]"}, identityUnknown},
		{"FMA Milos, the live action's 135 min say nothing for a film", fmaMilosMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Fullmetal Alchemist Milos 1080p", InfoHash: "m", DurationMs: 135 * 60000}, identityUnknown},
		{"Ghost in the Shell 1995 vs the 2017 live-action film", ghostInTheShellMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Ghost.in.the.Shell.2017.1080p.BluRay.x264-SPARKS.mkv"}, identityRejected},
		{"Ghost in the Shell, its own year", ghostInTheShellMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Ghost.in.the.Shell.1995.1080p.BluRay.x264-HDEX.mkv"}, identityConfirmed},
		{"a film from an earlier year is another film", ghostInTheShellMedia(), 1, hibiketorrent.AnimeTorrent{Name: "Ghost.in.the.Shell.1989.1080p.mkv"}, identityRejected},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newIdentityCheck(newWorkRef(tc.media, tc.ep), func() map[int]bool { return seasonSizesFrom(yuYuHakushoMetadata()) })
			tor := tc.t
			c.noteProvider([]*hibiketorrent.AnimeTorrent{&tor})
			got, why := c.verdict(&tor)
			assert.Equal(t, tc.want.String(), got.String(), "reason: %s", why)
		})
	}
}

// Sonarr/TVDB names carry the franchise's first year, not the season's: a series accepts any
// year inside its run and only rejects a year after its run. Earlier years need AniList's
// relations (identity_franchise_test.go); without them, as here, they are accepted.
func TestIdentity_YearsOfASeries(t *testing.T) {
	tv, finished, releasing := anilist.MediaFormatTv, anilist.MediaStatusFinished, anilist.MediaStatusReleasing
	series := func(id, start, end int, status anilist.MediaStatus, romaji string) *anilist.CompleteAnime {
		m := &anilist.CompleteAnime{ID: id, Format: &tv, Status: &status, Duration: new(24),
			StartDate: &anilist.CompleteAnime_StartDate{Year: new(start)}, Title: &anilist.CompleteAnime_Title{Romaji: new(romaji)}}
		if end > 0 {
			m.EndDate = &anilist.CompleteAnime_EndDate{Year: new(end)}
		}
		return m
	}
	// AniList data checked on 2026-12-02.
	spyS3 := series(177937, 2025, 2025, finished, "SPY×FAMILY Season 3")
	bleachTYBW3 := series(169755, 2024, 2024, finished, "BLEACH: Sennen Kessen-hen - Soukoku-tan")
	aotFinal := series(110277, 2020, 2021, finished, "Shingeki no Kyojin: The Final Season")
	hxh1999 := series(136, 1999, 2001, finished, "HUNTER×HUNTER")
	hxh2011 := series(11061, 2011, 2014, finished, "HUNTER×HUNTER (2011)")
	niaListon := series(206949, 2026, 0, releasing, "Kyouran Reijou Nia Liston")
	tests := []struct {
		name  string
		media *anilist.CompleteAnime
		rel   string
		want  identity
	}{
		{"Spy x Family Season 3 named with 2022", spyS3, "Spy x Family (2022) - S03E01 - Mission 38 [WEBDL-1080p].mkv", identityUnknown},
		{"Bleach TYBW part 3 named with 2004", bleachTYBW3, "Bleach (2004) - S17E14 - The Last 9 Days [Bluray-1080p].mkv", identityUnknown},
		{"Attack on Titan Final Season named with 2013", aotFinal, "[Judas] Attack on Titan (2013) - S04E01.mkv", identityUnknown},
		{"Attack on Titan Final Season, its second year (start ±1)", aotFinal, "Attack.on.Titan.2021.S04E17.1080p.WEB.mkv", identityConfirmed},
		{"a year inside a long run says nothing", series(21, 1999, 0, releasing, "ONE PIECE"), "One.Piece.2015.E700.1080p.mkv", identityUnknown},
		{"Spy x Family Season 3 with its own year", spyS3, "Spy x Family (2025) S03E01 1080p", identityConfirmed},
		{"remake: Hunter x Hunter 1999 vs the 2011 series", hxh1999, "Hunter x Hunter (2011) - S01E01 [Bluray-1080p].mkv", identityRejected},
		{"remake, scene name", hxh1999, "Hunter.x.Hunter.2011.E01.1080p.BluRay.x264.mkv", identityRejected},
		{"a year right after the run (late release)", hxh1999, "Hunter x Hunter (2002) - 01 [DVD].mkv", identityUnknown},
		{"Hunter x Hunter 2011 vs the 1999 series without AniList relations: accepted", hxh2011, "Hunter x Hunter (1999) - S01E01 [DVD].mkv", identityUnknown},
		{"airing (Nia Liston, 2026): its own year", niaListon, "Nia Liston (2026) - S01E09 [WEBDL-1080p].mkv", identityConfirmed},
		{"airing: next year is still inside the run", niaListon, "Nia.Liston.2027.S01E20.1080p.WEB.mkv", identityConfirmed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newIdentityCheck(newWorkRef(tc.media, 1), nil)
			v, why := c.verdict(&hibiketorrent.AnimeTorrent{Name: tc.rel})
			assert.Equal(t, tc.want.String(), v.String(), why)
		})
	}
}

func TestIdentity_Length(t *testing.T) {
	ms := func(min float64) int64 { return int64(min * 60000) }
	tests := []struct {
		name    string
		ep      int
		lengths map[string]int64 // info hash → probed length (0: header without one)
		judge   string
		want    identity
	}{
		{"24 min fits", 3, map[string]int64{"a": ms(23.6)}, "a", identityConfirmed},
		{"50 min is another work", 3, map[string]int64{"a": ms(50)}, "a", identityRejected},
		{"16 min is still an episode (-35 %)", 3, map[string]int64{"a": ms(16)}, "a", identityConfirmed},
		{"33 min is too long (+35 %)", 3, map[string]int64{"a": ms(33)}, "a", identityRejected},
		{"unknown length: no rejection, no advantage", 3, map[string]int64{"a": 0}, "a", identityUnknown},
		{"never read", 3, nil, "a", identityUnknown},
		{"episode 1, 50 min, nothing else read: a double-length premiere?", 1, map[string]int64{"a": ms(50)}, "a", identityUnknown},
		{"episode 1, 50 min while another release is 24 min: another work", 1, map[string]int64{"a": ms(50), "b": ms(24)}, "a", identityRejected},
		{"last episode (112), 48 min, nothing else: kept", 112, map[string]int64{"a": ms(48)}, "a", identityUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newIdentityCheck(newWorkRef(yuYuHakushoMedia(), tc.ep), nil)
			for h, l := range tc.lengths {
				c.noteProbe(h, l)
			}
			v, why := c.verdict(&hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho - " + fmt.Sprintf("%02d", tc.ep), InfoHash: tc.judge})
			assert.Equal(t, tc.want.String(), v.String(), why)
			assert.False(t, c.needsLength(tc.judge) && tc.lengths != nil, "a read length isn't read again")
		})
	}
	// AniList without a length: lengths say nothing.
	media := yuYuHakushoMedia()
	media.Duration = nil
	c := newIdentityCheck(newWorkRef(media, 3), nil)
	c.noteProbe("a", ms(50))
	v, _ := c.verdict(&hibiketorrent.AnimeTorrent{Name: "Yu Yu Hakusho 03", InfoHash: "a"})
	assert.Equal(t, identityUnknown, v)
}

// --- End to end: FindBestTorrent with the bug report's results, fake TorBox and fake headers.

type identityRelease struct {
	hash   string
	name   string
	cached bool
	files  []string
	tracks *trackprobe.Tracks // what the header says (nil: the probe finds no tracks)
	batch  bool
}

type identityDebrid struct {
	debrid.Provider
	files map[string][]string
}

func (d *identityDebrid) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	return torboxLikeInfo(opts.InfoHash, d.files[opts.InfoHash]), nil
}

type identityRun struct {
	media    *anilist.CompleteAnime
	meta     *metadata.AnimeMetadata
	episode  int
	releases []identityRelease
	pref     TrackPreference
	wait     bool                  // the profile waits for the release with its language
	cache    *trackprobe.Cache     // nil: a fresh one
	noProbe  bool                  // the probe step is off (no linker)
	anilist  anilist.AnilistClient // AniList for the relations (nil: one that only knows the media)
	linker   *stubLinker           // set by run
	logs     *logBuffer            // set by run
	extra    func(o *TrackProbeOptions)
}

const providerID = "aiostreams-torrent-provider"

func (r *identityRun) platform() platform.Platform {
	if r.anilist != nil {
		return &relationsPlatform{client: r.anilist}
	}
	return &singleMediaPlatform{client: &singleMediaAnilist{media: r.media}}
}

func (r *identityRun) run(t *testing.T) (*Result, error) {
	t.Helper()
	buf := &logBuffer{}
	logger := zerolog.New(buf)
	r.logs = buf

	bank := util.NewRef[extension.UnifiedBank](extbank.NewStandalone())
	var torrents []*hibiketorrent.AnimeTorrent
	files := map[string][]string{}
	tracks := map[string]*trackprobe.Tracks{}
	cached := map[string]bool{}
	for _, rel := range r.releases {
		torrents = append(torrents, &hibiketorrent.AnimeTorrent{
			Name: rel.name, InfoHash: rel.hash, MagnetLink: "magnet:?xt=urn:btih:" + rel.hash,
			Provider: providerID, Seeders: 10, IsBatch: rel.batch, Confirmed: true,
		})
		files[rel.hash] = rel.files
		tracks[rel.hash] = rel.tracks
		cached[rel.hash] = rel.cached
	}
	search := &TestSearchProvider{CanSmartSearch: true, SearchResults: map[string][]*hibiketorrent.AnimeTorrent{"": torrents, "1080p": torrents, "720p": torrents}}
	bank.Get().Set(providerID, extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: providerID, Type: extension.TypeAnimeTorrentProvider, Name: "AIOStreams"}, search))
	var mp metadata_provider.Provider = &fakeMetadataProvider{meta: r.meta}
	repo := itorrent.NewRepository(&itorrent.NewRepositoryOptions{Logger: &logger, MetadataProviderRef: util.NewRef(mp), ExtensionBankRef: bank})
	repo.SetSettings(&itorrent.RepositorySettings{DefaultAnimeProvider: providerID})
	s := New(&NewAutoSelectOptions{
		Logger: &logger, TorrentRepository: repo, MetadataProvider: util.NewRef(mp),
		Platform: util.NewRef[platform.Platform](r.platform()),
	})

	postSearchSort := func(ts []*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus {
		out := make([]*TorrentWithCacheStatus, 0, len(ts))
		for _, t := range ts {
			out = append(out, &TorrentWithCacheStatus{Torrent: t, IsCached: cached[t.InfoHash]})
		}
		return out
	}
	var cfg findConfig
	if !r.noProbe {
		r.linker = &stubLinker{}
		cache := r.cache
		if cache == nil {
			cache = trackprobe.NewCache(t.TempDir(), 0)
		}
		o := &TrackProbeOptions{Preference: r.pref, TrackProbeOptions: releases.TrackProbeOptions{
			Linker: r.linker, ProviderID: "torbox", Cache: cache, TopN: DefaultProbeTopN,
			Pace: time.Millisecond, Stagger: time.Hour, WaitForLanguage: r.wait,
			Probe: func(_ context.Context, link string) (*trackprobe.Tracks, error) {
				tr := tracks[strings.TrimPrefix(link, "stub://")]
				if tr == nil {
					return &trackprobe.Tracks{}, nil
				}
				cp := *tr
				return &cp, nil
			},
		}}
		if r.extra != nil {
			r.extra(o)
		}
		cfg.trackProbe = o
	}
	profile := &anime.AutoSelectProfile{Resolutions: []string{"1080p"}}
	return s.findBestTorrent(context.Background(), r.media, r.episode, profile, SelectionModeDebrid, postSearchSort, nil, &identityDebrid{files: files}, cfg)
}

// The probed tracks of the bug report (2026-11-29): the live action has audio it/es/ja/en and
// subtitles it/en/es/es/ja; the anime releases have English subtitles. Lengths: 50 min and 24 min.
func liveActionTracks() *trackprobe.Tracks {
	return &trackprobe.Tracks{
		Audio:      []trackprobe.Track{audio("ita"), audio("spa"), audio("jpn"), audio("eng")},
		Subtitles:  []trackprobe.Track{sub("ita", "", "", "S_TEXT/UTF8", false), enASS, sub("spa", "", "Forzati", "S_TEXT/UTF8", true), esSRT, sub("jpn", "", "", "S_TEXT/UTF8", false)},
		DurationMs: 50*60000 + 12000,
	}
}

func animeTracks(subtitles ...trackprobe.Track) *trackprobe.Tracks {
	return &trackprobe.Tracks{Audio: []trackprobe.Track{audio("jpn"), audio("eng")}, Subtitles: subtitles, DurationMs: 23*60000 + 39000}
}

func singleFile(name string) []string { return []string{name} }

func packFiles(format string, from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf(format, i))
	}
	return out
}

func yyhEpisode1Releases() []identityRelease {
	return []identityRelease{
		{hash: "b0nes", name: yyhB0NES, cached: true, files: singleFile(yyhB0NES), tracks: animeTracks(enASS)},
		{hash: "me7alh01", name: yyhMe7alh01, cached: true, files: singleFile(yyhMe7alh01), tracks: liveActionTracks()},
		{hash: "chotab", name: yyhChotab, cached: true, files: singleFile(yyhChotab), tracks: animeTracks(enASS)},
		{hash: "italian", name: yyhItalianPack, cached: true, batch: true, files: packFiles("Yu Yu Hakusho Completa/Yu Yu Hakusho - %03d.mkv", 1, 112),
			tracks: &trackprobe.Tracks{Audio: []trackprobe.Track{audio("ita")}, DurationMs: 24 * 60000}},
		{hash: "sonarr", name: yyhSonarr, cached: true, files: singleFile(yyhSonarr), tracks: animeTracks(enASS)},
		{hash: "blackrabbit", name: yyhBlackRabbit, cached: true, files: singleFile(yyhBlackRabbit), tracks: animeTracks(enASS)},
		{hash: "kitsune", name: yyhKitsune, cached: true, files: singleFile(yyhKitsune), tracks: animeTracks(enASS)},
		{hash: "mircrew", name: yyhMIRCrew, cached: false, batch: true, files: packFiles("Yu.Yu.Hakusho.S01e%02d.Ita.Eng.Spa.Jap.720p.SubS-Me7alh.mkv", 1, 5), tracks: liveActionTracks()},
	}
}

func yyhEpisode3Releases() []identityRelease {
	return []identityRelease{
		{hash: "me7alh03", name: yyhMe7alh03, cached: true, files: singleFile(yyhMe7alh03), tracks: liveActionTracks()},
		{hash: "italian", name: yyhItalianPack, cached: true, batch: true, files: packFiles("Yu Yu Hakusho Completa/Yu Yu Hakusho - %03d.mkv", 1, 112),
			tracks: &trackprobe.Tracks{Audio: []trackprobe.Track{audio("ita")}, DurationMs: 24 * 60000}},
		{hash: "mircrew", name: yyhMIRCrew, cached: false, batch: true, files: packFiles("Yu.Yu.Hakusho.S01e%02d.Ita.Eng.Spa.Jap.720p.SubS-Me7alh.mkv", 1, 5), tracks: liveActionTracks()},
	}
}

// The release-blocking bug: Spanish subtitles made the live action win episode 1 and the only
// 1080p release of episode 3 was the live action.
func TestFindBestTorrent_YuYuHakushoNeverPlaysTheLiveAction(t *testing.T) {
	spanishFirst := NewTrackPreference("es-419, spa, es, spanish, eng, en, english", "jpn, jp, ja, japanese", "")
	liveAction := map[string]bool{"me7alh01": true, "me7alh03": true, "mircrew": true}
	tests := []struct {
		name     string
		episode  int
		releases []identityRelease
		pref     TrackPreference
		wait     bool
		want     string
	}{
		{"episode 1, Spanish first", 1, yyhEpisode1Releases(), spanishFirst, false, "b0nes"},
		{"episode 1, Spanish first, waits for its language", 1, yyhEpisode1Releases(), spanishFirst, true, "b0nes"},
		{"episode 1, no language preference", 1, yyhEpisode1Releases(), TrackPreference{}, false, "b0nes"},
		{"episode 3, Spanish first", 3, yyhEpisode3Releases(), spanishFirst, false, "italian"},
		{"episode 3, Spanish first, waits for its language", 3, yyhEpisode3Releases(), spanishFirst, true, "italian"},
		{"episode 3, no language preference", 3, yyhEpisode3Releases(), TrackPreference{}, false, "italian"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: tc.episode, releases: tc.releases, pref: tc.pref, wait: tc.wait}
			res, err := r.run(t)
			require.NoError(t, err, r.logs.String())
			require.NotNil(t, res)
			got := res.OriginalTorrent.InfoHash
			assert.False(t, liveAction[got], "picked the live action %q", res.OriginalTorrent.Name)
			assert.Equal(t, tc.want, got, r.logs.String())
			if res.Fallback != nil {
				assert.False(t, liveAction[res.Fallback.OriginalTorrent.InfoHash], "falls back to the live action")
			}
			assert.NotContains(t, r.logs.String(), "stub://")
		})
	}
}

// The 2026-11-29 probe of the live action sits in the cache as a v2 entry, without a length. It
// must be read again for its length, not trusted as "unknown".
func TestFindBestTorrent_OldCacheEntryIsReadAgainForItsLength(t *testing.T) {
	cache := trackprobe.NewCache(t.TempDir(), 0)
	for _, rel := range yyhEpisode1Releases() {
		if rel.hash != "me7alh01" && rel.hash != "b0nes" {
			continue
		}
		tr := *rel.tracks
		tr.DurationMs, tr.DurationUnknown = 0, true // what a v2 entry gives back
		require.NoError(t, cache.Put(trackprobe.Key("torbox", rel.hash, "/"+rel.files[0]), &tr))
	}
	r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: 1, releases: yyhEpisode1Releases(),
		pref: NewTrackPreference("spa, eng", "jpn", ""), cache: cache}
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "b0nes", res.OriginalTorrent.InfoHash, r.logs.String())
	assert.Contains(t, r.linker.calls, "me7alh01", "the v2 entry is read again")
	got, ok := cache.Get(trackprobe.Key("torbox", "me7alh01", "/"+yyhMe7alh01))
	require.True(t, ok)
	assert.False(t, got.DurationUnknown, "the v3 result replaced the old entry")
}

// One Piece (1999 anime) vs the 2023 Netflix series: the Netflix release has Spanish subtitles,
// the anime release only English.
func TestFindBestTorrent_OnePieceNeverPlaysTheNetflixSeries(t *testing.T) {
	nf := "One.Piece.2023.S01E01.ROMANCE.DAWN.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-FLUX.mkv"
	anime := "One Piece (1999) - S01E01 - I'm Luffy! The Man Who Will Become the Pirate King! [Bluray-1080p].mkv"
	op := func() *metadata.AnimeMetadata {
		return &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{"1": {Episode: "1", SeasonNumber: 1, EpisodeNumber: 1, AbsoluteEpisodeNumber: 1}}}
	}
	r := &identityRun{media: onePieceMedia(), meta: op(), episode: 1, pref: NewTrackPreference("spa, eng", "jpn", ""), releases: []identityRelease{
		{hash: "nf", name: nf, cached: true, files: singleFile(nf), tracks: &trackprobe.Tracks{Subtitles: []trackprobe.Track{esSRT, enASS}, DurationMs: 61 * 60000}},
		{hash: "anime", name: anime, cached: true, files: singleFile(anime), tracks: animeTracks(enASS)},
	}}
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "anime", res.OriginalTorrent.InfoHash, r.logs.String())
	// 2023 is inside the airing anime's run: the year doesn't reject it, its length does.
	assert.Contains(t, r.linker.calls, "nf", "the Netflix release is read for its length")
	assert.Contains(t, r.logs.String(), "another work: 61 min, the anime's episodes are 24 min")
	assert.NotContains(t, r.logs.String(), "year 2023 in the name")
}

// Movies: the live-action film is rejected by its year; a film without a year ranks below one
// whose year matches.
func TestFindBestTorrent_Movies(t *testing.T) {
	liveAction := "Fullmetal.Alchemist.2017.1080p.NF.WEB-DL.DDP5.1.x264-NTG.mkv"
	noYear := "[Group] Fullmetal Alchemist - The Sacred Star of Milos [1080p].mkv"
	withYear := "Fullmetal Alchemist The Sacred Star of Milos (2011) [BD 1080p].mkv"
	meta := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{"1": {Episode: "1", EpisodeNumber: 1, AbsoluteEpisodeNumber: 1}}}
	r := &identityRun{media: fmaMilosMedia(), meta: meta, episode: 1, pref: NewTrackPreference("spa, eng", "jpn", ""), releases: []identityRelease{
		{hash: "la", name: liveAction, cached: true, files: singleFile(liveAction), tracks: &trackprobe.Tracks{Subtitles: []trackprobe.Track{esSRT}, DurationMs: 135 * 60000}},
		{hash: "noyear", name: noYear, cached: true, files: singleFile(noYear), tracks: &trackprobe.Tracks{Subtitles: []trackprobe.Track{esSRT}, DurationMs: 110 * 60000}},
		{hash: "year", name: withYear, cached: true, files: singleFile(withYear), tracks: &trackprobe.Tracks{Subtitles: []trackprobe.Track{enASS}, DurationMs: 110 * 60000}},
	}}
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "year", res.OriginalTorrent.InfoHash, r.logs.String())

	// Only the live action and the film without a year: the film without a year.
	r.releases = r.releases[:2]
	res, err = r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "noyear", res.OriginalTorrent.InfoHash, r.logs.String())
}

// Only the live action is left: a clear error for the TV, never the live action.
func TestFindBestTorrent_OnlyTheLiveActionFails(t *testing.T) {
	r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: 3, pref: NewTrackPreference("spa", "jpn", ""), releases: []identityRelease{
		{hash: "me7alh03", name: yyhMe7alh03, cached: true, files: singleFile(yyhMe7alh03), tracks: liveActionTracks()},
	}}
	res, err := r.run(t)
	assert.Nil(t, res)
	assert.ErrorIs(t, err, ErrOnlyOtherWorks)
	assert.Contains(t, err.Error(), "live-action")

	// Rejected by name before anything is checked.
	r.releases = []identityRelease{{hash: "la", name: "Yu.Yu.Hakusho.2023.S01E03.1080p.NF.WEB-DL.mkv", cached: true, files: singleFile("Yu.Yu.Hakusho.2023.S01E03.1080p.NF.WEB-DL.mkv")}}
	_, err = r.run(t)
	assert.ErrorIs(t, err, ErrOnlyOtherWorks)
	assert.Empty(t, r.linker.calls)
}

// Episode 3 with the suspicious live-action pack only left besides the live action: the pack is
// still picked (suspicious, not rejected), the live-action episode never.
func TestFindBestTorrent_SuspiciousIsTheLastResort(t *testing.T) {
	releases := yyhEpisode3Releases()
	r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: 3, pref: NewTrackPreference("spa", "jpn", ""),
		releases: []identityRelease{releases[0], releases[2]}}
	res, err := r.run(t)
	require.NoError(t, err, r.logs.String())
	assert.Equal(t, "mircrew", res.OriginalTorrent.InfoHash)
}

// A normal show (no namesake): nothing changes. The Spanish release still wins, and a release
// whose header couldn't be read isn't punished.
func TestFindBestTorrent_NormalShowUnchanged(t *testing.T) {
	tv, finished := anilist.MediaFormatTv, anilist.MediaStatusFinished
	media := &anilist.CompleteAnime{ID: 1, IsAdult: new(false), Format: &tv, Status: &finished, Episodes: new(26), Duration: new(24),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(1998)}, Title: &anilist.CompleteAnime_Title{Romaji: new("Cowboy Bebop")}}
	meta := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{"5": {Episode: "5", SeasonNumber: 1, EpisodeNumber: 5, AbsoluteEpisodeNumber: 5}}}
	a := "[SubsPlease] Cowboy Bebop - 05 (1080p) [AAAA].mkv"
	b := "[Erai-raws] Cowboy Bebop - 05 [1080p][Multiple Subtitle].mkv"
	r := &identityRun{media: media, meta: meta, episode: 5, pref: NewTrackPreference("spa, eng", "jpn", ""), releases: []identityRelease{
		{hash: "a", name: a, cached: true, files: singleFile(a), tracks: animeTracks(enASS)},
		{hash: "b", name: b, cached: true, files: singleFile(b), tracks: animeTracks(enASS, esASS)},
	}}
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "b", res.OriginalTorrent.InfoHash, r.logs.String())

	// #70: the Spanish release's header can't be read (it promises Spanish by name), the English
	// one is confirmed by its length: nothing points to another work, so the name still wins.
	hinted := "[Group] Cowboy Bebop - 05 [1080p] [Sub Español].mkv"
	r.releases[1] = identityRelease{hash: "b", name: hinted, cached: true, files: singleFile(hinted)}
	r.extra = func(o *TrackProbeOptions) {
		inner := o.Probe
		o.Probe = func(ctx context.Context, link string) (*trackprobe.Tracks, error) {
			if strings.HasSuffix(link, "://b") {
				return nil, fmt.Errorf("file host too slow")
			}
			return inner(ctx, link)
		}
	}
	res, err = r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "b", res.OriginalTorrent.InfoHash, r.logs.String())
	r.extra = nil
	r.releases[1] = identityRelease{hash: "b", name: b, cached: true, files: singleFile(b)}

	// Headers without a length (or unreadable): the language decides, as before.
	r.releases[0].tracks = &trackprobe.Tracks{Subtitles: []trackprobe.Track{enASS}}
	r.releases[1].tracks = &trackprobe.Tracks{Subtitles: []trackprobe.Track{esASS}}
	res, err = r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "b", res.OriginalTorrent.InfoHash, r.logs.String())
}

// Episode 3 when the live action's header can't be read: the results show another work (the
// 5-episode pack), so the unchecked live action doesn't win over the anime pack, whose length is
// read and fits.
func TestFindBestTorrent_UncheckedPickReplacedWhenResultsShowAnotherWork(t *testing.T) {
	r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: 3, releases: yyhEpisode3Releases(),
		pref: NewTrackPreference("spa, eng", "jpn", "")}
	r.extra = func(o *TrackProbeOptions) {
		inner := o.Probe
		o.Probe = func(ctx context.Context, link string) (*trackprobe.Tracks, error) {
			if strings.HasSuffix(link, "://me7alh03") {
				return nil, fmt.Errorf("file host too slow")
			}
			return inner(ctx, link)
		}
	}
	res, err := r.run(t)
	require.NoError(t, err, r.logs.String())
	assert.Equal(t, "italian", res.OriginalTorrent.InfoHash, r.logs.String())
	assert.Contains(t, r.logs.String(), "couldn't be checked while the results contain another show with the same name")
}

// rateLinker answers every link request with a 429.
type rateLinker struct{ calls []string }

func (l *rateLinker) CachedFileLink(_ context.Context, opts debrid.CachedFileLinkOptions) (*debrid.CachedFileLink, error) {
	l.calls = append(l.calls, opts.InfoHash)
	return nil, debrid.ErrRateLimited
}

// After a 429 the check reads no more headers (the pick stays unknown).
func TestFindBestTorrent_RateLimitStopsTheChecks(t *testing.T) {
	rl := &rateLinker{}
	r := &identityRun{media: yuYuHakushoMedia(), meta: yuYuHakushoMetadata(), episode: 3, pref: NewTrackPreference("spa", "jpn", ""), releases: []identityRelease{
		{hash: "chotab", name: "Yu Yu Hakusho S01E03 1080p BluRay x264-Chotab.mkv", cached: true, files: singleFile("Yu Yu Hakusho S01E03 1080p BluRay x264-Chotab.mkv")},
		{hash: "other", name: "Yu Yu Hakusho S01E03 1080p WEB x264-Other.mkv", cached: true, files: singleFile("Yu Yu Hakusho S01E03 1080p WEB x264-Other.mkv")},
	}}
	r.extra = func(o *TrackProbeOptions) { o.Linker = rl }
	res, err := r.run(t)
	require.NoError(t, err)
	assert.Equal(t, "chotab", res.OriginalTorrent.InfoHash)
	assert.Len(t, rl.calls, 1, "one 429, then no more link requests")
}

// Regression on an airing show (Nia Liston, AniList 206949, 2026): real release names of the
// provider (2026-12-02) are never rejected nor suspicious, including the partial packs of an
// airing show and names with the airing year.
func TestIdentity_NiaListonReleasesKept(t *testing.T) {
	tv, releasing := anilist.MediaFormatTv, anilist.MediaStatusReleasing
	nia := &anilist.CompleteAnime{ID: 206949, Format: &tv, Status: &releasing, Episodes: new(25), Duration: new(24),
		StartDate: &anilist.CompleteAnime_StartDate{Year: new(2026)},
		Title:     &anilist.CompleteAnime_Title{Romaji: new("Kyouran Reijou Nia Liston"), English: new("Nia Liston: The Merciless Maiden")}}
	for _, name := range []string{
		"[SubsPlus+] Nia Liston - The Merciless Maiden - S01E09 (ADN WEB-DL 1080p AVC AAC) [60BCE224].mkv",
		"Nia.Liston.The.Merciless.Maiden.S01E09.1080p.AMZN.WEB-DL.JPN.AAC2.0.H.264.MSubs-ToonsHub.mkv",
		"Nia.Liston.The.Merciless.Maiden.S01E09.Restless.Summer.Break.1080p.BILI.WEB-DL.JPN.AAC2.0.H.265.MSubs-ToonsHub.mkv",
		"Nia.Liston.The.Merciless.Maiden.S01E09.The.Restless.Summer.Break.1080p.HIDIVE.WEB-DL.JPN.AAC2.0.H.264.ESub-ToonsHub.mkv",
		"[DKB] Kyouran Reijou Nia Liston - S01E09 [1080p][HEVC x265 10bit][BB53B922].mkv",
		"[Doomdos] - Kyouran Reijou Nia Liston Byoujaku Reijou ni Tensei shita Kamigoroshi no Bujin no Karei Naru Musouroku - S01E09 [1080p IQ WEB-DL] [Nia Liston The Merciless Maiden].mkv",
		"nia.liston.the.merciless.maiden.s01e09.1080p.web.h264-sugoi[EZTVx.to].mkv",
		"Безжалостная леди Ниа Листон / Kyouran Reijou Nia Liston [01x01-05 из 25] (2026) WEBRip-HEVC 1080p by ZaLmanVsk | P L | Dream Cast AiLiberty Studio Band",
		"Nia Liston (2026) - S01E09 - The Restless Summer Break [WEBDL-1080p].mkv",
	} {
		c := newIdentityCheck(newWorkRef(nia, 9), nil)
		v, why := c.verdict(&hibiketorrent.AnimeTorrent{Name: name, IsBatch: strings.Contains(name, "01x01-")})
		assert.NotEqual(t, identityRejected, v, "%s: %s", name, why)
		assert.NotEqual(t, identitySuspicious, v, "%s: %s", name, why)
	}
}
