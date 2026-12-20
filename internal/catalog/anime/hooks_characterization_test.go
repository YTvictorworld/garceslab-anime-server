package anime_test

// Characterization of the schedule's plugin hook (S-18b (d), #51), recorded before the hook
// manager was passed in instead of read from the global one. Golden file:
// testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1).

import (
	"seanime/internal/catalog/anime"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCharScheduleHooks(t *testing.T) {
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	rec := hooktest.Record(hm)

	media := charMedia(9711, "Hook Scheduled", withEpisodes(12), withStatus(anilist.MediaStatusReleasing))
	schedule := &anilist.AnimeAiringSchedule{
		Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{
			newAnimeSchedule(media.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 3, 60)}),
		}},
	}
	items := anime.GetScheduleItems(hm, schedule, charCollection(charEntry{media: media, status: anilist.MediaListStatusCurrent}))
	require.Len(t, items, 1)

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", "== GetScheduleItems\n"+rec.Text())
}
