package matching

// Characterization test of the scanner's matching rules (refactor step S-14, PR 2 of the grouped
// refactor): the title normalization (also given to extensions as $scannerUtils), the string
// similarity and the matcher that tells which anime a file belongs to. The torrent analyzer uses
// them to find an episode's file in a debrid release; they move into the releases module
// without changing (the rest of the scanner is parked). This golden file must pass the same
// before and after. Regenerate only on purpose:
//
//	go test ./<this package> -run Characterization -update-golden

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func charMedia(id int, format anilist.MediaFormat, year int, romaji, english string, synonyms ...string) *anilist.CompleteAnime {
	f, finished := format, anilist.MediaStatusFinished
	eps := 12
	m := &anilist.CompleteAnime{ID: id, Format: &f, Status: &finished, Episodes: &eps,
		StartDate: &anilist.CompleteAnime_StartDate{Year: &year},
		Title:     &anilist.CompleteAnime_Title{Romaji: new(romaji)}}
	if english != "" {
		m.Title.English = new(english)
	}
	for _, s := range synonyms {
		m.Synonyms = append(m.Synonyms, new(s))
	}
	return m
}

func TestCharacterizationMatcher(t *testing.T) {
	all := []*anilist.CompleteAnime{
		charMedia(16498, anilist.MediaFormatTv, 2013, "Shingeki no Kyojin", "Attack on Titan", "AoT"),
		charMedia(20958, anilist.MediaFormatTv, 2017, "Shingeki no Kyojin Season 2", "Attack on Titan Season 2"),
		charMedia(104578, anilist.MediaFormatTv, 2019, "Shingeki no Kyojin Season 3 Part 2", "Attack on Titan Season 3 Part 2"),
		charMedia(21087, anilist.MediaFormatTv, 2016, "One Punch Man", "One-Punch Man"),
		charMedia(21, anilist.MediaFormatTv, 1999, "ONE PIECE", "ONE PIECE"),
		charMedia(141902, anilist.MediaFormatMovie, 2022, "ONE PIECE FILM RED", "One Piece Film: Red"),
		charMedia(154587, anilist.MediaFormatTv, 2023, "Sousou no Frieren", "Frieren: Beyond Journey’s End"),
		charMedia(11061, anilist.MediaFormatTv, 2011, "HUNTER×HUNTER (2011)", "Hunter x Hunter (2011)"),
		charMedia(136, anilist.MediaFormatTv, 1999, "HUNTER×HUNTER", "Hunter x Hunter"),
		charMedia(269, anilist.MediaFormatTv, 2004, "BLEACH", "Bleach"),
		charMedia(116674, anilist.MediaFormatTv, 2022, "BLEACH: Sennen Kessen-hen", "Bleach: Thousand-Year Blood War"),
		charMedia(392, anilist.MediaFormatTv, 1992, "Yuu☆Yuu☆Hakusho", "Yu Yu Hakusho: Ghost Files"),
	}
	paths := []string{
		"/anime/Attack on Titan/[SubsPlease] Shingeki no Kyojin - 05 (1080p).mkv",
		"/anime/Attack on Titan/Season 2/[Group] Attack on Titan S2 - 03.mkv",
		"/anime/AoT S3 Part 2/[Judas] Shingeki no Kyojin S3P2 - 04.mkv",
		"/anime/One Punch Man/One.Punch.Man.S01E02.1080p.mkv",
		"/anime/One Piece/[Erai-raws] One Piece - 1071 [1080p].mkv",
		"/anime/One Piece Film Red (2022)/One.Piece.Film.Red.2022.1080p.BluRay.mkv",
		"/anime/Frieren/[SubsPlease] Sousou no Frieren - 12 (1080p).mkv",
		"/anime/Hunter x Hunter (2011)/[HorribleSubs] Hunter X Hunter - 148 [720p].mkv",
		"/anime/Hunter x Hunter 1999/Hunter x Hunter (1999) - 62.mkv",
		"/anime/Bleach/Bleach - 366.mkv",
		"/anime/Bleach TYBW/[SubsPlease] Bleach - Sennen Kessen-hen - 13 (1080p).mkv",
		"/anime/Yu Yu Hakusho/[B0NES] Yu Yu Hakusho (1992) - 001 (1080p).mkv",
		"/anime/Unknown Show/Some Unknown Show - 01.mkv",
		"/anime/Specials/Attack on Titan OVA - 01.mkv",
	}
	var out bytes.Buffer
	for _, legacy := range []bool{false, true} {
		var lfs []*localfile.LocalFile
		for _, p := range paths {
			lfs = append(lfs, localfile.NewLocalFile(p, "/anime"))
		}
		mc := NewMediaContainer(&MediaContainerOptions{AllMedia: NormalizedMediaFromAnilistComplete(all)})
		logger := zerolog.Nop()
		m := &Matcher{LocalFiles: lfs, MediaContainer: mc, Logger: &logger, UseLegacyMatching: legacy}
		require.NoError(t, m.MatchLocalFilesWithMedia())
		fmt.Fprintf(&out, "== legacy=%v\n", legacy)
		for _, lf := range lfs {
			fmt.Fprintf(&out, "  %s -> %d\n", lf.Path, lf.MediaId)
		}
	}
	ids := make([]int, 0)
	for _, nm := range NormalizedMediaFromAnilistComplete(all) {
		ids = append(ids, nm.ID)
	}
	sort.Ints(ids)
	fmt.Fprintf(&out, "normalized media: %v\n", ids)
	checkMatchingGolden(t, "matcher_characterization.golden", out.Bytes())
}

func checkMatchingGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(string(got)), "the matching changed (golden file %s)", path)
}
