package localplatform_test

// Characterization of the order and events of the per-profile lists' plugin hooks (S-18b (d),
// #51), recorded before the hook manager was passed in instead of read from the global one.
// Golden file: testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1).

import (
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"seanime/internal/profiles/profilestest"
	"seanime/internal/util"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCharLocalPlatformHooks(t *testing.T) {
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})

	e := newEnvWithHooks(t, hm)
	// The events hold Unix times of e.now: a fixed instant in UTC, so the golden file doesn't
	// depend on the machine's time zone.
	e.now = time.Date(2026, 11, 23, 20, 0, 0, 0, time.UTC)
	p := e.profile(t, "Ana")
	lp, ctx := e.platform(p)
	require.NoError(t, lp.UpdateEntry(ctx, profilestest.MediaDelta, status(anilist.MediaListStatusCurrent), nil, new(3), nil, nil))

	rec := hooktest.Record(hm)
	var out strings.Builder
	step := func(name string, err error) {
		t.Helper()
		require.NoError(t, err, name)
		fmt.Fprintf(&out, "== %s\n%s", name, rec.Text())
		rec.Reset()
	}
	_, err := lp.GetAnimeCollection(ctx, true)
	step("GetAnimeCollection, bypassing the cache", err)
	_, err = lp.GetAnimeCollection(ctx, false)
	step("GetAnimeCollection, cached", err)
	_, err = lp.GetRawAnimeCollection(ctx, false)
	step("GetRawAnimeCollection, cached", err)
	_, err = lp.RefreshAnimeCollection(ctx)
	step("RefreshAnimeCollection", err)
	err = lp.UpdateEntryProgress(ctx, profilestest.MediaDelta, 4, new(24))
	step("UpdateEntryProgress", err)
	_, err = lp.GetAnime(ctx, profilestest.MediaDelta)
	step("GetAnime", err)

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", out.String())
}
