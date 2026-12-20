package anime_test

// Characterization of the schedule's plugin hook (S-18b (d), #51), recorded before the hook
// manager was passed in instead of read from the global one. Golden file:
// testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1).

import (
	"seanime/internal/catalog/anime"
	"seanime/internal/hook"
	"seanime/internal/hook/hooktest"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCharScheduleHooks(t *testing.T) {
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	prev := hook.GlobalHookManager
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prev) })
	rec := hooktest.Record(hm)

	media := charMedia(9711, "Hook Scheduled", withEpisodes(12), withStatus(anilist.MediaStatusReleasing))
	schedule := &anilist.AnimeAiringSchedule{
		Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{
			newAnimeSchedule(media.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 3, 60)}),
		}},
	}
	items := anime.GetScheduleItems(schedule, charCollection(charEntry{media: media, status: anilist.MediaListStatusCurrent}))
	require.Len(t, items, 1)

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", "== GetScheduleItems\n"+rec.Text())
}
