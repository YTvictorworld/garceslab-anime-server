package debridstream

// The stream start walks the state machine of plan §4.6 bis (start_run.go): for each path of the
// start (the ones the characterization goldens lock), the states it goes through, in order. A move
// the rules refuse would be skipped and show here as a missing state.

import (
	"context"
	"errors"
	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addHookProvider runs onAdd while the release is being added.
type addHookProvider struct {
	*flowProvider
	onAdd func()
}

func (p *addHookProvider) AddTorrent(opts debrid.AddTorrentOptions) (string, error) {
	if p.onAdd != nil {
		p.onAdd()
	}
	return p.flowProvider.AddTorrent(opts)
}

type runRecorder struct {
	mu   sync.Mutex
	runs []*startRun
}

func (r *runRecorder) add(run *startRun) {
	r.mu.Lock()
	r.runs = append(r.runs, run)
	r.mu.Unlock()
}

func (r *runRecorder) last() *startRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.runs) == 0 {
		return nil
	}
	return r.runs[len(r.runs)-1]
}

func statesOf(run *startRun) []domain.StartState {
	var out []domain.StartState
	for _, st := range run.steps() {
		out = append(out, st.To)
	}
	return out
}

const (
	sAdding   = domain.StartAdding
	sDown     = domain.StartDownloading
	sChoose   = domain.StartChoosingFile
	sLink     = domain.StartWaitingLink
	sReady    = domain.StartReady
	sStalled  = domain.StartStalled
	sCancel   = domain.StartCancelled
	sFailed   = domain.StartFailed
	tvClient  = "tv-a"
	webClient = "web"
)

func directOpts(hash string) *StartStreamOptions {
	return &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent(hash), FileId: "1", ClientId: tvClient, PlaybackType: PlaybackTypeExternalPlayer}
}

func pickedOpts(hash string) *StartStreamOptions {
	return &StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", Torrent: charTorrent(hash), ClientId: tvClient, PlaybackType: PlaybackTypeExternalPlayer}
}

func relayedOpts(hash string, t StreamPlaybackType) *StartStreamOptions {
	return &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent(hash), FileId: "1", ClientId: webClient, PlaybackType: t}
}

func autoOpts() *StartStreamOptions {
	return &StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: tvClient, PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true}
}

func waitedRelease(repo *Repository) {
	repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
		return &playbackTorrent{
			torrent: charTorrent("spa"), fileId: "spa.mkv", waitLanguage: "Spanish",
			fallback: &playbackTorrent{torrent: charTorrent("eng"), fileId: "eng.mkv"},
		}, nil
	}
}

func TestStartWalksTheStateMachine(t *testing.T) {
	setTestTune(t, func(tu *tunables) {
		tu.pendingFilesPoll, tu.pendingFilesLimit = 5*time.Millisecond, 150*time.Millisecond
		tu.languageStall = 80 * time.Millisecond
	})
	tests := []struct {
		name   string
		setup  func(p *flowProvider)
		player *fakePlayer
		ctx    context.Context
		opts   *StartStreamOptions
		before func(s *flowScenario, p *addHookProvider) // before the start
		after  func(s *flowScenario)                     // after the start returned
		want   []domain.StartState
		reason string // part of the last step's reason
	}{
		{
			name: "file known, link comes", opts: directOpts("k1"),
			after: func(s *flowScenario) { s.settle("item-k1"); close(s.provider.gate("item-k1")) },
			want:  []domain.StartState{sAdding, sDown, sLink, sReady}, reason: "the link came",
		},
		{
			name: "progress while the link is prepared", opts: directOpts("k2"),
			after: func(s *flowScenario) {
				s.settle("item-k2")
				s.flow.progressOf("item-k2") <- 30
				s.flow.progressOf("item-k2") <- 60
				s.waitMessage("Downloading torrent: 60%") // both reports counted before the link
				close(s.provider.gate("item-k2"))
			},
			want: []domain.StartState{sAdding, sDown, sLink, sDown, sReady},
		},
		{
			name: "uncached release, files read after adding (#75)",
			setup: func(p *flowProvider) {
				p.pending["k3"] = []*debrid.TorrentItemFile{flowFile("Show - 09.mkv", 0)}
				p.after = 2
			},
			opts:  pickedOpts("k3"),
			after: func(s *flowScenario) { s.settle("item-k3"); close(s.provider.gate("item-k3")) },
			want:  []domain.StartState{sAdding, sDown, sChoose, sLink, sReady},
		},
		{
			name: "uncached release, files never found",
			setup: func(p *flowProvider) {
				p.pending["k4"] = []*debrid.TorrentItemFile{flowFile("x.mkv", 0)}
				p.after = 1 << 30
			},
			opts: pickedOpts("k4"),
			want: []domain.StartState{sAdding, sDown, sChoose, sFailed}, reason: "files were not found within 150ms",
		},
		{
			name:  "file list unreadable",
			setup: func(p *flowProvider) { p.infoErr["k5"] = errors.New("torrent info failed") },
			opts:  pickedOpts("k5"),
			want:  []domain.StartState{sFailed}, reason: "torrent info failed",
		},
		{
			name:  "the service refuses the release",
			setup: func(p *flowProvider) { p.addErr = errors.New("too many active torrents") },
			opts:  directOpts("k6"),
			want:  []domain.StartState{sAdding, sFailed}, reason: "too many active torrents",
		},
		{
			name:  "the link fails",
			setup: func(p *flowProvider) { p.fail["item-k7"] = errors.New("torrent is dead") },
			opts:  directOpts("k7"),
			after: func(s *flowScenario) { s.settle("item-k7"); close(s.provider.gate("item-k7")) },
			want:  []domain.StartState{sAdding, sDown, sLink, sFailed}, reason: "no link: torrent is dead",
		},
		{
			name:   "language wait stalls, another release starts (#54)",
			setup:  func(p *flowProvider) { close(p.gate("item-eng")) },
			opts:   autoOpts(),
			before: func(s *flowScenario, _ *addHookProvider) { waitedRelease(s.repo) },
			want:   []domain.StartState{sAdding, sDown, sLink, sStalled, sAdding, sLink, sReady},
		},
		{
			name: "waited-for release fails, another release starts (#54)",
			setup: func(p *flowProvider) {
				p.fail["item-spa"] = errors.New("download stalled")
				close(p.gate("item-spa"))
				close(p.gate("item-eng"))
			},
			opts:   autoOpts(),
			before: func(s *flowScenario, _ *addHookProvider) { waitedRelease(s.repo) },
			want:   []domain.StartState{sAdding, sDown, sLink, sAdding, sLink, sReady},
		},
		{
			name: "auto-select finds nothing", opts: autoOpts(),
			before: func(s *flowScenario, _ *addHookProvider) {
				s.repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
					return nil, errors.New("no torrents found")
				}
			},
			want: []domain.StartState{sFailed}, reason: "no torrents found",
		},
		{
			name: "superseded while preparing (#256)", opts: directOpts("k8"),
			ctx:  playback.WithViewerSession(context.Background(), "old", func() error { return playback.ErrStartSuperseded }),
			want: []domain.StartState{sCancel}, reason: "a newer start on this device replaced it",
		},
		{
			name: "session ended while preparing (#263)", opts: directOpts("k9"),
			ctx:  playback.WithViewerSession(context.Background(), "gone", func() error { return playback.ErrStartSessionEnded }),
			want: []domain.StartState{sCancel}, reason: "the device's viewing session ended",
		},
		{
			name: "replaced while the release is added", opts: directOpts("k10"),
			before: func(s *flowScenario, p *addHookProvider) {
				p.onAdd = func() { s.repo.CancelDirectStream(tvClient, nil) }
			},
			want: []domain.StartState{sAdding, sCancel}, reason: "replaced or cancelled while the release was added",
		},
		{
			name: "cancelled while the files are awaited",
			setup: func(p *flowProvider) {
				p.pending["k11"] = []*debrid.TorrentItemFile{flowFile("x.mkv", 0)}
				p.after = 1 << 30
			},
			opts: pickedOpts("k11"),
			after: func(s *flowScenario) {
				s.waitMessage("find the release's files")
				s.repo.CancelDirectStream(tvClient, &CancelStreamOptions{RemoveTorrent: true})
			},
			want: []domain.StartState{sAdding, sDown, sChoose, sCancel},
		},
		{
			name: "cancelled while the link is prepared", opts: directOpts("k12"),
			after: func(s *flowScenario) { s.settle("item-k12"); s.repo.CancelDirectStream(tvClient, nil) },
			want:  []domain.StartState{sAdding, sDown, sLink, sCancel}, reason: "cancelled or replaced",
		},
		{
			name: "built-in player plays, then can't load the file (#257)", player: &fakePlayer{},
			opts: relayedOpts("k13", PlaybackTypeNativePlayer),
			after: func(s *flowScenario) {
				s.settle("item-k13")
				close(s.provider.gate("item-k13"))
				waitFor(s.t, "the player", func() bool { s.player.mu.Lock(); defer s.player.mu.Unlock(); return s.player.onFailed != nil })
				s.player.mu.Lock()
				f := s.player.onFailed
				s.player.mu.Unlock()
				f()
				f() // a second report changes nothing
			},
			want: []domain.StartState{sAdding, sDown, sLink, sReady, sFailed}, reason: "the player couldn't load the file",
		},
		{
			name: "built-in player can't prepare the stream", player: &fakePlayer{playErr: errors.New("no playback info")},
			opts:  relayedOpts("k14", PlaybackTypeNativePlayer),
			after: func(s *flowScenario) { s.settle("item-k14"); close(s.provider.gate("item-k14")) },
			want:  []domain.StartState{sAdding, sDown, sLink, sReady, sFailed}, reason: "no playback info",
		},
		{
			name: "built-in player closed while selecting", player: &fakePlayer{closeAt: "begin"},
			opts: relayedOpts("k15", PlaybackTypeNativePlayer),
			want: []domain.StartState{sCancel}, reason: "the player was closed",
		},
		{
			name: "the parked desktop player", opts: relayedOpts("k16", PlaybackTypeDefault),
			after: func(s *flowScenario) { s.settle("item-k16"); close(s.provider.gate("item-k16")) },
			want:  []domain.StartState{sAdding, sDown, sLink, sReady, sFailed}, reason: "parked",
		},
		{
			name: "a plugin checks the link after progress", opts: directOpts("k17"),
			before: func(*flowScenario, *addHookProvider) {
				hook.GlobalHookManager.OnDebridSkipStreamCheck().BindFunc(func(e hook_resolver.Resolver) error {
					e.(*DebridSkipStreamCheckEvent).PreventDefault()
					return e.Next()
				})
			},
			after: func(s *flowScenario) {
				s.settle("item-k17")
				s.flow.progressOf("item-k17") <- 50
				s.waitMessage("Downloading torrent: 50%")
				close(s.provider.gate("item-k17"))
			},
			want: []domain.StartState{sAdding, sDown, sLink, sDown, sLink, sReady},
		},
		{
			name: "a plugin takes the link", opts: directOpts("k18"),
			before: func(*flowScenario, *addHookProvider) {
				hook.GlobalHookManager.OnDebridSendStreamToMediaPlayer().BindFunc(func(e hook_resolver.Resolver) error {
					e.(*DebridSendStreamToMediaPlayerEvent).PreventDefault()
					return e.Next()
				})
			},
			after: func(s *flowScenario) { s.settle("item-k18"); close(s.provider.gate("item-k18")) },
			want:  []domain.StartState{sAdding, sDown, sLink, sReady},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			s := newFlowScenario(t, &out, tt.name, tt.setup)
			hooked := &addHookProvider{flowProvider: s.flow}
			s.repo.provider = mo.Some[debrid.Provider](hooked)
			if tt.player != nil {
				s.withPlayer(tt.player)
			}
			rec := &runRecorder{}
			s.repo.streamManager.onStartRun = rec.add
			if tt.before != nil {
				tt.before(s, hooked)
			}
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			s.startCtx(ctx, tt.opts)
			if tt.after != nil {
				tt.after(s)
			}
			last := tt.want[len(tt.want)-1]
			waitFor(t, "the start to reach "+string(last), func() bool {
				run := rec.last()
				return run != nil && len(run.steps()) >= len(tt.want)
			})
			// Let the start's goroutine finish (it hides the loader; a refused start sends nothing):
			// no step may follow.
			waitFor(t, "the start to finish", func() bool {
				if len(s.ws.all()) == 0 {
					return true
				}
				for _, e := range s.ws.all() {
					if e.kind == events.HideIndefiniteLoader {
						return true
					}
				}
				return false
			})
			time.Sleep(20 * time.Millisecond)
			run := rec.last()
			require.NotNil(t, run)
			assert.Equal(t, tt.want, statesOf(run))
			steps := run.steps()
			if tt.reason != "" {
				assert.Contains(t, steps[len(steps)-1].Reason, tt.reason)
			}
			for _, st := range steps {
				assert.NotEmpty(t, st.Reason, "every step says why: %+v", st)
				assert.NotContains(t, st.Reason, "https://", "a reason never holds a link")
			}
		})
	}
}

// A move the rules refuse is logged (states only, never the reason) and skipped; a move after the
// start ended is skipped silently.
func TestStartRunLogsRefusedMoves(t *testing.T) {
	var buf strings.Builder
	logger := zerolog.New(&buf)
	run := &startRun{machine: domain.NewStartMachine(), logger: &logger}

	run.move(domain.StartReady, "https://cdn.invalid/secret")
	assert.Equal(t, domain.StartSelecting, run.state())
	assert.Contains(t, buf.String(), `"from":"selecting","to":"ready"`)
	assert.NotContains(t, buf.String(), "cdn.invalid")

	buf.Reset()
	run.move(domain.StartFailed, "auto-select found nothing")
	run.move(domain.StartFailed, "again")
	run.move(domain.StartCancelled, "late")
	assert.Equal(t, domain.StartFailed, run.state())
	assert.Empty(t, buf.String())

	run = &startRun{machine: domain.NewStartMachine(), logger: &logger}
	run.move(domain.StartAdding, "adding")
	run.moveOnce(domain.StartAdding, "adding again")
	assert.Len(t, run.steps(), 1)
	assert.Empty(t, buf.String())
}
