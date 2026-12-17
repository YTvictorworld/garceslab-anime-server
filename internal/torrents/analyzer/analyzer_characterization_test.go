package torrent_analyzer

// Characterization test of "which file of a release is episode N" (refactor step S-14, PR 2 of
// the grouped refactor). For fixed file lists it records what the analyzer answers today, with
// the media forced (every auto-select analysis) and with the matcher choosing it (the debrid and
// torrent stream fallback without auto-select): each file's media, episode, AniDB episode and
// type, and the file it picks for each episode. (GetMainFileByEpisode is left out: it reads a map,
// so with two main files of one episode it returns either; nothing in the server calls it.) The analyzer and the scanner's matching logic it
// uses move into the releases module without changing; this golden file must pass the same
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
	"strconv"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/util"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func TestCharacterizationAnalyzeTorrentFiles(t *testing.T) {
	lists := []struct {
		name  string
		paths []string
	}{
		{"single episodes with extras", []string{
			"Long Franchise/[Group] Long Franchise - 01 (1080p).mkv",
			"Long Franchise/[Group] Long Franchise - 02 (1080p).mkv",
			"Long Franchise/[Group] Long Franchise - 03 (1080p).mkv",
			"Long Franchise/[Group] Long Franchise - 03 (1080p)-thumb.jpg",
			"Long Franchise/[Group] Long Franchise - 04v2 (1080p).mkv",
			"Long Franchise/Extras/[Group] Long Franchise - NCOP1 (1080p).mkv",
			"Long Franchise/Extras/[Group] Long Franchise - NCED (1080p).mkv",
			"Long Franchise/Specials/[Group] Long Franchise - S01 (1080p).mkv",
			"Long Franchise/[Group] Long Franchise - 12 END (1080p).mkv",
		}},
		{"season folder with SxxEyy", []string{
			"Long Franchise/Season 1/Long.Franchise.S01E01.1080p.WEB-DL.mkv",
			"Long Franchise/Season 1/Long.Franchise.S01E02.1080p.WEB-DL.mkv",
			"Long Franchise/Season 1/Long.Franchise.S01E10.1080p.WEB-DL.mkv",
			"Long Franchise/Season 1/Long.Franchise.S01E01.1080p.WEB-DL.srt",
		}},
		{"episode words and odd names", []string{
			"Long Franchise Episode 5 [1080p].mp4",
			"Long Franchise - Ep06 - The Title.mkv",
			"Long Franchise E07.mkv",
			"Long Franchise 08.avi",
			"Long Franchise - 09 [BD][x265].mkv",
			"Long Franchise - Movie.mkv",
			"Long Franchise - OVA.mkv",
		}},
		{"absolute numbers past the season", []string{
			"Long Franchise - 11.mkv",
			"Long Franchise - 13.mkv",
			"Long Franchise - 24.mkv",
		}},
		{"only non-video files", []string{
			"Long Franchise - 01.ass",
			"Long Franchise - 02.ass",
		}},
	}

	var out bytes.Buffer
	for _, forced := range []bool{true, false} {
		for _, l := range lists {
			client := &chainAnilist{n: 1}
			logger := zerolog.Nop()
			a := NewAnalyzer(&NewAnalyzerOptions{
				Logger:      &logger,
				Filepaths:   l.paths,
				Media:       chainMedia(1, 1),
				PlatformRef: util.NewRef[platform.Platform](&chainPlatform{client: client}),
				ForceMatch:  forced,
			})
			fmt.Fprintf(&out, "== %s (forced=%v)\n", l.name, forced)
			analysis, err := a.AnalyzeTorrentFiles()
			if err != nil {
				fmt.Fprintf(&out, "error: %v\n\n", err)
				continue
			}
			for _, f := range analysis.GetFiles() {
				lf := f.GetLocalFile()
				fmt.Fprintf(&out, "  [%d] %s media=%d episode=%d anidb=%q type=%q main=%v\n", f.GetIndex(), f.GetPath(),
					lf.MediaId, lf.Metadata.Episode, lf.Metadata.AniDBEpisode, lf.Metadata.Type, lf.IsMain())
			}
			for ep := 0; ep <= 13; ep++ {
				if f, ok := analysis.GetFileByAniDBEpisode(strconv.Itoa(ep)); ok {
					fmt.Fprintf(&out, "  anidb %d -> [%d]\n", ep, f.GetIndex())
				}
			}
			for _, special := range []string{"S1", "OP1", "ED1"} {
				if f, ok := analysis.GetFileByAniDBEpisode(special); ok {
					fmt.Fprintf(&out, "  anidb %s -> [%d]\n", special, f.GetIndex())
				}
			}
			main := analysis.GetCorrespondingMainFiles()
			selected := analysis.GetIndices(main)
			sort.Ints(selected)
			unselected := analysis.GetUnselectedIndices(main)
			sort.Ints(unselected)
			all := analysis.GetIndices(analysis.GetCorrespondingFiles())
			sort.Ints(all)
			other := analysis.GetIndices(analysis.GetUnselectedFiles())
			sort.Ints(other)
			fmt.Fprintf(&out, "  main=%v unselected=%v corresponding=%v other=%v\n\n", selected, unselected, all, other)
		}
	}

	path := filepath.Join("testdata", "analyzer_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, out.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(out.String()), "the analysis changed (golden file %s)", path)
}
