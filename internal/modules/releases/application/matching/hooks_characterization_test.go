package matching

// Characterization of the order and events of the matcher's and the file hydrator's plugin hooks
// (S-18b (d), #51), recorded before the hook manager was passed in instead of read from the
// global one. Golden file: testdata/hooks_characterization.golden (rewrite with
// UPDATE_HOOK_GOLDEN=1).

import (
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"seanime/internal/releases/localfile"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The per-file hooks run from one goroutine per file.
var perFileHooks = []string{"OnScanLocalFileMatched", "OnScanLocalFileHydrationStarted", "OnScanLocalFileHydrated"}

func TestCharMatchingHooks(t *testing.T) {
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	rec := hooktest.Record(hm)

	all := []*anilist.CompleteAnime{
		charMedia(154587, anilist.MediaFormatTv, 2023, "Sousou no Frieren", "Frieren: Beyond Journey’s End"),
	} // one media: the container keeps its media in a map, so with more their order changes
	var lfs []*localfile.LocalFile
	for _, p := range []string{
		"/anime/Frieren/[SubsPlease] Sousou no Frieren - 12 (1080p).mkv",
		"/anime/Unknown Show/Some Unknown Show - 01.mkv",
	} {
		lfs = append(lfs, localfile.NewLocalFile(p, "/anime"))
	}
	mc := NewMediaContainer(&MediaContainerOptions{AllMedia: NormalizedMediaFromAnilistComplete(all)})
	logger := zerolog.Nop()

	var out strings.Builder
	m := &Matcher{LocalFiles: lfs, MediaContainer: mc, Logger: &logger, HookManager: hm}
	require.NoError(t, m.MatchLocalFilesWithMedia())
	fmt.Fprintf(&out, "== Matcher\n%s", rec.Text(perFileHooks...))
	rec.Reset()

	fh := &FileHydrator{
		LocalFiles:  lfs,
		AllMedia:    mc.NormalizedMedia,
		PlatformRef: util.NewRef[platform.Platform](testmocks.NewFakePlatformBuilder().Build()),
		Logger:      &logger,
		HookManager: hm,
	}
	fh.HydrateMetadata()
	fmt.Fprintf(&out, "== FileHydrator\n%s", rec.Text(perFileHooks...))

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", out.String())
}
