package debrid_client

// Garceslab Anime: one INFO line per debrid stream start with the duration of each step
// (issue #43), so slow steps and regressions show in the server log. It only carries
// durations, the media id, the episode and the outcome: never a name, link, hash or token.

import (
	"seanime/internal/modules/releases/application/autoselect"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

type startTimings struct {
	mu      sync.Mutex
	start   time.Time
	steps   autoselect.StepTimings // auto-select: search, rank, file list, analyze, probe
	manual  time.Duration          // manual selection: analysing the chosen torrent
	add     time.Duration
	link    time.Duration
	logged  bool
	mediaId int
	episode int
}

func newStartTimings(mediaId, episode int) *startTimings {
	return &startTimings{start: time.Now(), mediaId: mediaId, episode: episode}
}

func (st *startTimings) setSteps(s autoselect.StepTimings) {
	st.mu.Lock()
	st.steps = s
	st.mu.Unlock()
}

func (st *startTimings) setManual(d time.Duration) {
	st.mu.Lock()
	st.manual = d
	st.mu.Unlock()
}

func (st *startTimings) setAdd(d time.Duration) {
	st.mu.Lock()
	st.add = d
	st.mu.Unlock()
}

func (st *startTimings) setLink(d time.Duration) {
	st.mu.Lock()
	st.link = d
	st.mu.Unlock()
}

// log writes the line once; outcome is "ok", "failed" or "cancelled".
func (st *startTimings) log(logger *zerolog.Logger, outcome string) {
	if st == nil || logger == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.logged {
		return
	}
	st.logged = true
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	files := st.steps.FileList
	if st.manual > 0 {
		files = st.manual
	}
	logger.Info().
		Int("mediaId", st.mediaId).
		Int("episode", st.episode).
		Str("outcome", outcome).
		Int64("searchMs", ms(st.steps.Search)).
		Int64("cacheCheckMs", ms(st.steps.Rank)).
		Int64("fileListMs", ms(files)).
		Int64("analyzeMs", ms(st.steps.Analyze)).
		Int64("probeMs", ms(st.steps.Probe)).
		Int64("addMs", ms(st.add)).
		Int64("linkMs", ms(st.link)).
		Int64("totalMs", ms(time.Since(st.start))).
		Msg("debridstream: Stream start timings")
}
