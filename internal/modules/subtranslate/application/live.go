package application

import (
	"sort"
	"sync"
	"time"

	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/translate"
)

// viewerStale is how long a device counts as watching without news (the TV reports every 15 s).
const viewerStale = 2 * time.Minute

// liveViewer is a device of a job: where it is and whether it watches now.
type liveViewer struct {
	profileID int64
	position  time.Duration
	paused    bool
	watching  bool
	updated   time.Time
}

// liveJob is the in-memory state of an unfinished job. Every field is guarded by Service.mu.
type liveJob struct {
	job     Job
	reasons map[domain.Reason]bool
	viewers map[string]*liveViewer // by client id ("" = a request without a device)

	codec    string
	header   string
	duration time.Duration
	chapters []Chapter
	lines    map[int]domain.Line // source lines by read order
	complete bool                // every source line is known
	// extracting: an extraction runs; extractFails counts failures in a row.
	extracting   bool
	extractFails int // readings in a row stopped by a format problem without new lines
	netFails     int // readings in a row that failed (the wait before the next one grows)
	// linesAtExtract is how many source lines there were when the running reading started.
	linesAtExtract int
	retryAt        time.Time

	done     map[int]PartLine // translated lines by read order
	inflight map[int]bool
	lineSeq  map[int]int64 // last change of each line (source arrival or translation)
	seq      int64
	chunks   map[int64]*runningChunk

	translator *ChunkTranslator
	glossary   []domain.GlossaryEntry
	pairs      []domain.TranslatedPair // translated lines, for the glossary memory
	// speed: lines per second and tokens per line, measured.
	linesPerSec   float64
	tokensPerLine float64
	tokensPerSec  float64

	// persistMu serializes the saves of this job (persist).
	persistMu sync.Mutex
	// extractCancel stops the running extraction (a manual cancel).
	extractCancel func()
	// headerLoaded: header, chapters and duration are known (else the extraction reads them).
	headerLoaded bool
	headers      map[int]string // every track's header, for switching the source
	candidates   []domain.Track // the other source tracks, best first
	chunkSeq     int64
	// gen grows when the job switches to another source track.
	gen int64

	lastStatus time.Time
	seekAt     time.Time
	firstSeen  time.Time
}

type runningChunk struct {
	gen    int64 // the job's source generation when it started
	lines  []int // read orders
	need   domain.Need
	cancel func()
}

func newLiveJob(j Job, now time.Time) *liveJob {
	return &liveJob{job: j, reasons: map[domain.Reason]bool{}, viewers: map[string]*liveViewer{}, lines: map[int]domain.Line{},
		done: map[int]PartLine{}, inflight: map[int]bool{}, lineSeq: map[int]int64{}, chunks: map[int64]*runningChunk{}, firstSeen: now}
}

// watchingViewers are the devices watching now (recent news).
func (lj *liveJob) watchingViewers(now time.Time) []domain.Viewer {
	var out []domain.Viewer
	for _, v := range lj.viewers {
		if v.watching && now.Sub(v.updated) < viewerStale {
			out = append(out, domain.Viewer{Position: v.position, Paused: v.paused})
		}
	}
	return out
}

func (lj *liveJob) priority(now time.Time) domain.Priority {
	reasons := make([]domain.Reason, 0, len(lj.reasons))
	for r := range lj.reasons {
		reasons = append(reasons, r)
	}
	started := len(lj.done) > 0 || lj.job.Watched
	return domain.JobPriority(len(lj.watchingViewers(now)) > 0, started, reasons)
}

// translatable lists the source lines that go to the model, in time order.
func (lj *liveJob) translatable(signs domain.SignsMode) []domain.Line {
	var out []domain.Line
	for _, l := range lj.lines {
		if domain.Translatable(lj.codec, l, signs) {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].ReadOrder < out[j].ReadOrder
	})
	return out
}

// planInput builds the planner's view of the job.
func (lj *liveJob) planInput(lines []domain.Line, now time.Time, slots int) domain.PlanInput {
	in := domain.PlanInput{Viewers: lj.watchingViewers(now), Slots: slots,
		ChunkLines: domain.AdaptiveChunkLines(lj.tokensPerSec, lj.tokensPerLine)}
	in.Lines = make([]domain.PlanLine, len(lines))
	in.Done = make([]bool, len(lines))
	in.InFlight = make([]bool, len(lines))
	for i, l := range lines {
		in.Lines[i] = domain.PlanLine{Index: i, Start: l.Start, End: l.End}
		_, in.Done[i] = lj.done[l.ReadOrder]
		in.InFlight[i] = lj.inflight[l.ReadOrder]
	}
	return in
}

// doneRanges are the translated stretches in seconds (consecutive done translatable lines).
func (lj *liveJob) doneRanges(lines []domain.Line) [][2]float64 {
	var out [][2]float64
	open := false
	for _, l := range lines {
		if _, ok := lj.done[l.ReadOrder]; ok {
			if !open {
				out = append(out, [2]float64{l.Start.Seconds(), l.End.Seconds()})
				open = true
			} else if e := l.End.Seconds(); e > out[len(out)-1][1] {
				out[len(out)-1][1] = e
			}
			continue
		}
		open = false
	}
	return out
}

// counts: translatable total, done, fallback.
func (lj *liveJob) counts(lines []domain.Line) (total, done, fallback int) {
	for _, l := range lines {
		if p, ok := lj.done[l.ReadOrder]; ok {
			done++
			if p.Fallback {
				fallback++
			}
		}
	}
	return len(lines), done, fallback
}

// recordSpeed keeps a moving average of the measured speed.
func (lj *liveJob) recordSpeed(lines int, usage Usage, wall time.Duration) {
	if lines == 0 || wall <= 0 {
		return
	}
	mix := func(old, v float64) float64 {
		if old == 0 {
			return v
		}
		return old*0.6 + v*0.4
	}
	lj.linesPerSec = mix(lj.linesPerSec, float64(lines)/wall.Seconds())
	if usage.CompletionTokens > 0 {
		lj.tokensPerLine = mix(lj.tokensPerLine, float64(usage.CompletionTokens)/float64(lines))
		if usage.PredictedMS > 0 {
			lj.tokensPerSec = mix(lj.tokensPerSec, float64(usage.CompletionTokens)/(usage.PredictedMS/1000))
		} else {
			lj.tokensPerSec = mix(lj.tokensPerSec, float64(usage.CompletionTokens)/wall.Seconds())
		}
	}
}

func presetOrDefault(name string) translate.Preset {
	p, err := translate.PresetByName(name)
	if err != nil {
		p, _ = translate.PresetByName("")
	}
	return p
}
