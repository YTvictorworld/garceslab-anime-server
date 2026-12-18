package autoselect

// Characterization test of the auto-select's release rules (refactor step S-14, PR 2 of the
// grouped refactor). It locks, for a fixed list of release names, what the rules say today: the
// subtitle hints in the name, the guess from the streaming source, the "same work?" verdicts for
// a series and a movie, the pack ranges, and the ranking of the list under several profiles. The
// rules move into the releases module without changing; this golden file must pass the same
// before and after. Regenerate only on purpose:
//
//	go test ./<this package> -run Characterization -update-golden

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// characterizationReleases are names seen in real searches (Yu Yu Hakusho's live action, One
// Piece's, Bleach packs, WEB releases with a source) and the usual fansub patterns.
var characterizationReleases = []struct {
	name     string
	provider string
	seeders  int
	batch    bool
}{
	{"[B0NES] Yu Yu Hakusho (1992) - 001 (1080p BD x265 Dual-Audio)", "nyaa", 40, false},
	{"Yu.Yu.Hakusho.S01e01.Ita.Eng.Spa.Jap.1080p.NF.WEB-DL.DDP5.1.H264-Me7alh", "torrentio", 300, false},
	{"Yu Yu Hakusho S01e01-05 [MIRCrew] ITA JAP 1080p", "torrentio", 20, true},
	{"[BlackRabbit] Yu Yu Hakusho - 01 [BD 1080p] [Multi-Subs]", "animetosho", 12, false},
	{"Yu Yu Hakusho - 01 (DVD 480p) [Kitsune]", "nyaa", 3, false},
	{"[kotopi] Yu Yu Hakusho - 01 (WEB 1080p) (sub. español)", "nekobt", 8, false},
	{"[Erai-raws] Yu Yu Hakusho - 01 [1080p CR WEB-DL AVC AAC][MultiSub]", "nyaa", 55, false},
	{"Yu Yu Hakusho 1992 Live Action JDrama 01 1080p", "torrentio", 5, false},
	{"[SubsPlease] Yu Yu Hakusho - 01 (720p) [ABCDEF12].mkv", "nyaa", 90, false},
	{"[ToonsHub] Yu Yu Hakusho E01 1080p DSNP WEB-DL AAC2.0 H.264 (Spanish, ESub)", "nyaa", 17, false},
	{"Yu Yu Hakusho - 01 [Latino] [Castellano Dub] 1080p", "torrentio", 9, false},
	{"Yu Yu Hakusho - 01 VOSE 1080p", "torrentio", 6, false},
	{"[Judas] Yu Yu Hakusho (Season 1) [BD 1080p][HEVC x265 10bit][Eng-Subs] (Batch)", "nyaa", 70, true},
	{"Yu Yu Hakusho 2023 S01E01 1080p NF WEB-DL es-419", "torrentio", 120, false},
	{"[Anime Time] Yu Yu Hakusho - 001 [1080p][HEVC][Dual Audio][Multi Sub]", "nyaa", 33, false},
	{"Yu Yu Hakusho - 01 [VOSTFR] [1080p]", "nyaa", 4, false},
	{"Yu Yu Hakusho ep01 Legendado PT-BR 720p", "torrentio", 2, false},
	{"[EMBER] Yu Yu Hakusho (1992) (Season 1) [1080p] [Dual Audio HEVC WEBRip] (Yuu Yuu Hakusho)", "nyaa", 61, true},
}

func characterizationTorrents() []*hibiketorrent.AnimeTorrent {
	out := make([]*hibiketorrent.AnimeTorrent, 0, len(characterizationReleases))
	for i, r := range characterizationReleases {
		out = append(out, &hibiketorrent.AnimeTorrent{
			Name: r.name, Provider: r.provider, Seeders: r.seeders, IsBatch: r.batch,
			InfoHash: fmt.Sprintf("hash%02d", i), Size: int64(1+i) * 100 * 1024 * 1024,
		})
	}
	return out
}

func characterizationSeries() *anilist.CompleteAnime {
	tv, finished := anilist.MediaFormatTv, anilist.MediaStatusFinished
	eps, minutes, start, end := 112, 23, 1992, 1995
	return &anilist.CompleteAnime{ID: 392, Format: &tv, Status: &finished, Episodes: &eps, Duration: &minutes,
		StartDate: &anilist.CompleteAnime_StartDate{Year: &start}, EndDate: &anilist.CompleteAnime_EndDate{Year: &end},
		Title: &anilist.CompleteAnime_Title{Romaji: new("Yuu☆Yuu☆Hakusho"), English: new("Yu Yu Hakusho")}}
}

func characterizationMovie() *anilist.CompleteAnime {
	movie, finished := anilist.MediaFormatMovie, anilist.MediaStatusFinished
	eps, minutes, year := 1, 106, 2016
	return &anilist.CompleteAnime{ID: 21519, Format: &movie, Status: &finished, Episodes: &eps, Duration: &minutes,
		StartDate: &anilist.CompleteAnime_StartDate{Year: &year}, EndDate: &anilist.CompleteAnime_EndDate{Year: &year},
		Title: &anilist.CompleteAnime_Title{Romaji: new("Kimi no Na wa."), English: new("Your Name.")}}
}

func TestCharacterizationReleaseRules(t *testing.T) {
	rules := NewNameRules(nil)
	var out bytes.Buffer
	torrents := characterizationTorrents()
	series := newIdentityCheck(newWorkRef(characterizationSeries(), 1), func() map[int]bool { return map[int]bool{112: true} })
	movie := newIdentityCheck(newWorkRef(characterizationMovie(), 1), nil)
	pref := NewTrackPreference("spa, es-419, english", "spa, jpn", "")

	fmt.Fprintf(&out, "preference: %+v empty=%v\n\n", pref, pref.IsEmpty())
	for _, tor := range torrents {
		fmt.Fprintf(&out, "%s\n", tor.Name)
		fmt.Fprintf(&out, "  hints=%v multiSub=%v\n", rules.SubtitleHints(tor.Name), rules.MultiSubtitleName(tor.Name))
		langs, label := rules.SourceSubtitleGuess(tor.Name)
		fmt.Fprintf(&out, "  source=%v %q label=%q liveAction=%v\n", langs, label, rules.sourceLabel(tor), rules.liveActionName(tor.Name))
		season, last, ok := packRange(tor.Name)
		fmt.Fprintf(&out, "  pack=%d,%d,%v suspicious=%q\n", season, last, ok, series.suspiciousPack(tor.Name))
		v, why := series.decide(tor)
		fmt.Fprintf(&out, "  series: %s (%s)\n", v, why)
		v, why = movie.decide(tor)
		fmt.Fprintf(&out, "  movie: %s (%s)\n", v, why)
		hs := pref.hintScore(rules, tor.Name)
		fmt.Fprintf(&out, "  hintScore=%d %q hinted=%v\n", hs.value, hs.lang, hs.hinted)
	}

	profiles := []struct {
		name    string
		profile *anime.AutoSelectProfile
		hints   []string
	}{
		{"no profile", nil, nil},
		{"1080p", &anime.AutoSelectProfile{Resolutions: []string{"1080p"}}, nil},
		{"1080p, prefer dual audio, avoid HEVC", &anime.AutoSelectProfile{Resolutions: []string{"1080p", "720p"},
			MultipleAudioPreference: anime.AutoSelectPreferencePrefer, MultipleSubsPreference: anime.AutoSelectPreferenceAvoid,
			PreferredCodecs: []string{"AVC, x264"}, PreferredSources: []string{"BD, BluRay", "WEB"}, BatchPreference: anime.AutoSelectPreferenceAvoid}, nil},
		{"preferred groups and languages", &anime.AutoSelectProfile{ReleaseGroups: []string{"Erai-raws", "kotopi"},
			PreferredLanguages: []string{"Spanish"}, Resolutions: []string{"1080p"}}, nil},
		{"excluded terms, min seeders", &anime.AutoSelectProfile{ExcludeTerms: []string{"Live Action", "DVD"}, MinSeeders: 5}, nil},
		{"1080p with Spanish subtitle hints", &anime.AutoSelectProfile{Resolutions: []string{"1080p"}}, []string{"es", "en"}},
	}
	s := newTestAutoSelect()
	for _, p := range profiles {
		ctx := context.Background()
		if p.hints != nil {
			ctx = context.WithValue(ctx, hintLanguagesKey, p.hints)
		}
		ranked := s.filterAndSort(ctx, characterizationTorrents(), p.profile, nil)
		fmt.Fprintf(&out, "\nranking, %s:\n", p.name)
		for i, tor := range ranked {
			fmt.Fprintf(&out, "  %2d. %s\n", i+1, tor.Name)
		}
		cached := func(ts []*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus {
			res := make([]*TorrentWithCacheStatus, 0, len(ts))
			for i, tor := range ts {
				res = append(res, &TorrentWithCacheStatus{Torrent: tor, IsCached: i%3 == 1})
			}
			return res
		}
		ranked = s.filterAndSort(ctx, characterizationTorrents(), p.profile, cached)
		fmt.Fprintf(&out, "ranking with every third release cached, %s:\n", p.name)
		for i, tor := range ranked {
			fmt.Fprintf(&out, "  %2d. %s\n", i+1, tor.Name)
		}
	}

	checkGolden(t, "release_rules_characterization.golden", out.Bytes())
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(string(got)), "the rules changed (golden file %s)", path)
}
