package availability

// Characterization test of the episode availability monitor (refactor step S-14, PR 2 of the
// grouped refactor): the status each episode of the library and the "missing episodes" list
// gets ("checking", then "available", "waiting" or "unknown", or none) for a fixed set of
// episodes and search answers. The monitor moves into the releases module without changing;
// this golden file must pass the same before and after. Regenerate only on purpose:
//
//	go test ./<this package> -run Characterization -update-golden

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/testmocks"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func TestCharacterizationEpisodeAvailability(t *testing.T) {
	now := time.Now()
	answers := map[int]struct {
		ok  bool
		err error
	}{
		1: {ok: true}, 2: {ok: false}, 3: {err: errors.New("provider down")}, 4: {ok: true},
	}
	var mu sync.Mutex
	var searched []string
	search := func(_ context.Context, provider string, media *anilist.BaseAnime, ep int) (bool, error) {
		mu.Lock()
		searched = append(searched, fmt.Sprintf("%s/%d/%d", provider, media.ID, ep))
		mu.Unlock()
		a := answers[ep]
		return a.ok, a.err
	}
	updated := make(chan struct{}, 16)
	m := NewMonitor(search, func() (string, bool) { return "fake-provider", true }, func() {
		select {
		case updated <- struct{}{}:
		default:
		}
	})
	t.Cleanup(m.Stop)

	finished := testmocks.NewBaseAnime(200, "Finished Show")
	finished.Status = new(anilist.MediaStatusFinished)
	episodes := []*anime.Episode{
		newTestEpisode(now.Add(-2*time.Hour), 1),
		newTestEpisode(now.Add(-3*time.Hour), 2),
		newTestEpisode(now.Add(-4*time.Hour), 3),
		newTestEpisode(now.Add(-72*time.Hour), 4),                                 // too old: not checked
		{BaseAnime: finished, EpisodeNumber: 5, ProgressNumber: 5},                // no air date, finished show
		{BaseAnime: testmocks.NewBaseAnime(300, "No metadata"), EpisodeNumber: 1}, // no metadata
		nil,
	}
	var out bytes.Buffer
	record := func(label string, ret []*anime.Episode) {
		fmt.Fprintf(&out, "%s:\n", label)
		for i, e := range ret {
			if e == nil {
				fmt.Fprintf(&out, "  [%d] nil\n", i)
				continue
			}
			fmt.Fprintf(&out, "  [%d] media=%d episode=%d status=%q\n", i, e.BaseAnime.ID, e.EpisodeNumber, e.TorrentAvailability)
		}
	}
	record("first read", m.WithEpisodes(episodes))
	// Wait until no episode is "checking" any more (the checks run in the background).
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		checking := false
		for _, e := range m.WithEpisodes(episodes) {
			if e != nil && e.TorrentAvailability == anime.EpisodeTorrentAvailabilityChecking {
				checking = true
			}
		}
		if !checking {
			break
		}
		select {
		case <-updated:
		case <-time.After(20 * time.Millisecond):
		}
	}
	record("after the checks", m.WithEpisodes(episodes))
	record("inputs unchanged", episodes)
	mu.Lock()
	n := len(searched)
	mu.Unlock()
	fmt.Fprintf(&out, "searches: %d\n", n)

	path := filepath.Join("testdata", "availability_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, out.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(out.String()), "the statuses changed (golden file %s)", path)
}
