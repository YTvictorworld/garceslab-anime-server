package debridstream

// Characterization test of the paths of the debrid stream start that the first golden
// (stream_characterization_test.go) doesn't walk, recorded before refactor step S-15 (e) turns
// the start into the state machine of plan §4.6 bis: the download progress, a release picked by
// hand (file list known, read after adding, never found, unreadable), the language wait giving up
// or not, the server's built-in player ("nativeplayer"), the start-failed hook that frees the
// relayed lane (#250, #257), a superseded or ended start (#256, #263), the plugin hooks that
// check the file or take the link, and a cancel while the files are awaited. For each path it
// locks every event with its receiver and payload, the calls to the debrid service and to the
// player, the viewer-session observer, the start-failed hook calls, the previous stream options
// and the slots left behind. Regenerate it only on purpose:
//
//	go test ./internal/modules/playback/application/debridstream -run Characterization -update-golden

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	playback "seanime/internal/modules/playback/contracts"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// flowProvider is a debrid service the test drives: per torrent item, a gate that releases its
// link (or its error) and a channel of download percentages it reports while it waits; per hash,
// a known file list, or one that is only readable from the account after `after` reads.
type flowProvider struct {
	*scriptedProvider
	fmu      sync.Mutex
	info     map[string]*debrid.TorrentInfo // GetTorrentInfo: the file list before adding
	infoErr  map[string]error               // GetTorrentInfo fails with this
	pending  map[string][]*debrid.TorrentItemFile
	after    int
	reads    map[string]int
	progress map[string]chan int
}

func newFlowProvider() *flowProvider {
	return &flowProvider{
		scriptedProvider: newScriptedProvider(),
		info:             map[string]*debrid.TorrentInfo{},
		infoErr:          map[string]error{},
		pending:          map[string][]*debrid.TorrentItemFile{},
		reads:            map[string]int{},
		progress:         map[string]chan int{},
	}
}

func (p *flowProvider) progressOf(id string) chan int {
	p.fmu.Lock()
	defer p.fmu.Unlock()
	ch, ok := p.progress[id]
	if !ok {
		ch = make(chan int)
		p.progress[id] = ch
	}
	return ch
}

// GetInstantAvailability: a hash whose file list is known before adding (or whose lookup fails)
// is cached on the service; one whose list is pending isn't, so a manual pick of it is added
// without the lookup.
func (p *flowProvider) GetInstantAvailability(hashes []string) map[string]debrid.TorrentItemInstantAvailability {
	p.fmu.Lock()
	defer p.fmu.Unlock()
	out := map[string]debrid.TorrentItemInstantAvailability{}
	for _, h := range hashes {
		_, known := p.info[h]
		_, failing := p.infoErr[h]
		if known || failing {
			out[h] = debrid.TorrentItemInstantAvailability{}
		}
	}
	return out
}

func (p *flowProvider) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	p.call("GetTorrentInfo hash=" + opts.InfoHash)
	p.fmu.Lock()
	defer p.fmu.Unlock()
	if err := p.infoErr[opts.InfoHash]; err != nil {
		return nil, err
	}
	if _, ok := p.pending[opts.InfoHash]; ok {
		return nil, fmt.Errorf("torbox: torrent info timed out (%w)", debrid.ErrFileListUnavailable)
	}
	if info, ok := p.info[opts.InfoHash]; ok {
		return info, nil
	}
	return nil, fmt.Errorf("unexpected hash %s", opts.InfoHash)
}

func (p *flowProvider) AddedTorrentFiles(id string) (*debrid.TorrentInfo, error) {
	hash := strings.TrimPrefix(id, "item-")
	p.fmu.Lock()
	p.reads[hash]++
	n := p.reads[hash]
	files, ok := p.pending[hash]
	after := p.after
	p.fmu.Unlock()
	if !ok {
		return nil, fmt.Errorf("torrent %s not in the account", id)
	}
	if n <= after {
		return &debrid.TorrentInfo{Hash: hash}, nil
	}
	return &debrid.TorrentInfo{Hash: hash, Files: files}, nil
}

func (p *flowProvider) GetTorrentStreamUrl(ctx context.Context, opts debrid.StreamTorrentOptions, itemCh chan debrid.TorrentItem) (string, error) {
	p.call(fmt.Sprintf("GetTorrentStreamUrl id=%s file=%s", opts.ID, opts.FileId))
	g := p.gate(opts.ID)
	prog := p.progressOf(opts.ID)
	p.mu.Lock()
	p.waiting[opts.ID] = true
	p.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case pct := <-prog:
			itemCh <- debrid.TorrentItem{Name: "Show - 01 (in the account)", CompletionPercentage: pct}
			continue
		case <-g:
		}
		break
	}
	p.mu.Lock()
	err := p.fail[opts.ID]
	p.mu.Unlock()
	if err != nil {
		return "", err
	}
	return "https://cdn.invalid/" + opts.ID + "/episode.mkv", nil
}

// fakePlayer is the server's built-in player ("nativeplayer") of the direct stream manager: it
// records what the start asks of it.
type fakePlayer struct {
	mu       sync.Mutex
	calls    []string
	open     bool
	closeAt  string // BeginOpen leaves the player closed (the user closed it while selecting)
	playErr  error
	onFailed func()
}

func (f *fakePlayer) rec(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakePlayer) BeginOpen(clientId string, step string, _ func()) bool {
	f.rec(fmt.Sprintf("BeginOpen client=%s step=%q", clientId, step))
	f.mu.Lock()
	f.open = f.closeAt != "begin"
	f.mu.Unlock()
	return true
}

func (f *fakePlayer) IsOpenActive(string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open
}

func (f *fakePlayer) UpdateOpenStep(clientId string, step string) bool {
	f.rec(fmt.Sprintf("UpdateOpenStep client=%s step=%q", clientId, step))
	return f.IsOpenActive(clientId)
}

func (f *fakePlayer) AbortOpen(clientId string, err error) {
	f.rec(fmt.Sprintf("AbortOpen client=%s err=%v", clientId, err))
}

func (f *fakePlayer) CloseOpen(clientId string) bool {
	f.rec(fmt.Sprintf("CloseOpen client=%q", clientId))
	return true
}

func (f *fakePlayer) PlayDebridStream(_ context.Context, path string, opts PlayDebridStreamOptions) error {
	f.rec(fmt.Sprintf("PlayDebridStream path=%q url=%s media=%d episode=%s file=%s client=%s onFailed=%v",
		path, opts.StreamUrl, opts.MediaId, opts.AnidbEpisode, opts.FileId, opts.ClientId, opts.OnFailed != nil))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onFailed = opts.OnFailed
	return f.playErr
}

func (f *fakePlayer) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// flowScenario is a streamScenario with the start-failed hook, the player and the previous
// stream options in its record.
type flowScenario struct {
	*streamScenario
	flow   *flowProvider
	player *fakePlayer
	failed atomic.Int32
}

func newFlowScenario(t *testing.T, out *strings.Builder, name string, setup func(*flowProvider)) *flowScenario {
	provider := newFlowProvider()
	if setup != nil {
		setup(provider)
	}
	repo, ws, obs := newSessionTestRepo(t, provider)
	fmt.Fprintf(out, "## %s\n", name)
	s := &flowScenario{
		streamScenario: &streamScenario{t: t, repo: repo, ws: ws, provider: provider.scriptedProvider, obs: obs, out: out},
		flow:           provider,
	}
	return s
}

func (s *flowScenario) withPlayer(p *fakePlayer) {
	s.player = p
	s.repo.directStreamManager = p
}

// startCtx starts with the start-failed hook installed (as the viewer sessions do for a relayed
// start) on top of ctx.
func (s *flowScenario) startCtx(ctx context.Context, opts *StartStreamOptions) {
	ctx = playback.WithStartFailedHook(ctx, func() { s.failed.Add(1) })
	err := s.repo.StartStream(ctx, opts)
	if err != nil {
		fmt.Fprintf(s.out, "StartStream error: %v\n", err)
	} else {
		s.out.WriteString("StartStream: ok\n")
	}
}

func (s *flowScenario) start(opts *StartStreamOptions) { s.startCtx(context.Background(), opts) }

// waitMessage waits until a stream state with this message was sent.
func (s *flowScenario) waitMessage(part string) {
	waitFor(s.t, fmt.Sprintf("a status with %q", part), func() bool {
		for _, m := range streamMessages(s.ws) {
			if strings.Contains(m, part) {
				return true
			}
		}
		return false
	})
}

func (s *flowScenario) hides(n int) {
	waitFor(s.t, fmt.Sprintf("%d hidden loaders", n), func() bool {
		c := 0
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader {
				c++
			}
		}
		return c >= n
	})
}

func (s *flowScenario) finish() {
	if s.player != nil {
		s.out.WriteString("-- player calls\n")
		for _, c := range s.player.all() {
			s.out.WriteString(c + "\n")
		}
	}
	fmt.Fprintf(s.out, "-- start-failed hook calls: %d\n", s.failed.Load())
	if prev, ok := s.repo.GetPreviousStreamOptions(); ok {
		fmt.Fprintf(s.out, "-- previous options: client=%s media=%d episode=%d type=%s\n", prev.ClientId, prev.MediaId, prev.EpisodeNumber, prev.PlaybackType)
	} else {
		s.out.WriteString("-- previous options: none\n")
	}
	s.streamScenario.finish()
}

func flowFile(path string, idx int) *debrid.TorrentItemFile {
	name := path[strings.LastIndex(path, "/")+1:]
	return &debrid.TorrentItemFile{ID: path, Index: idx, Name: name, Path: "/" + path, Size: 100}
}

func TestCharacterizationDebridStreamStartFlow(t *testing.T) {
	var out strings.Builder
	setTestTune(t, func(tu *tunables) {
		tu.pendingFilesPoll, tu.pendingFilesLimit = 5*time.Millisecond, 150*time.Millisecond
		tu.languageStall = 80 * time.Millisecond
	})

	// 1. The service reports its download progress while the link is prepared.
	s := newFlowScenario(t, &out, "download progress while the link is prepared", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("p1"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-p1")
	s.flow.progressOf("item-p1") <- 10
	s.waitMessage("Downloading torrent: 10%")
	s.flow.progressOf("item-p1") <- 55
	s.waitMessage("Downloading torrent: 55%")
	s.writeSorted("progress")
	close(s.provider.gate("item-p1"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 2. A release picked by hand whose file list the service knows: the chosen file of a pack.
	s = newFlowScenario(t, &out, "manual pick, file list known, file chosen in a pack", func(p *flowProvider) {
		p.info["pk"] = &debrid.TorrentInfo{Hash: "pk", Files: []*debrid.TorrentItemFile{flowFile("Show/Show - 01.mkv", 0), flowFile("Show/Show - 02.mkv", 1), flowFile("Show/Show - 03.mkv", 2)}}
	})
	idx := 1
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 2, AniDBEpisode: "2", Torrent: charTorrent("pk"), FileIndex: &idx, ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-pk")
	close(s.provider.gate("item-pk"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 3. A release picked by hand that the service hasn't cached: added first, its file chosen
	// from the account once the service has the metadata (#75).
	s = newFlowScenario(t, &out, "manual pick, uncached, files read after adding", func(p *flowProvider) {
		p.pending["un"] = []*debrid.TorrentItemFile{flowFile("Show - 09.mkv", 0)}
		p.after = 2
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", Torrent: charTorrent("un"), ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-un")
	close(s.provider.gate("item-un"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 4. ... and whose files never show up: the start fails after the limit.
	s = newFlowScenario(t, &out, "manual pick, uncached, files never found", func(p *flowProvider) {
		p.pending["nf"] = []*debrid.TorrentItemFile{flowFile("x.mkv", 0)}
		p.after = 1 << 30
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", Torrent: charTorrent("nf"), ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.hides(1)
	s.writeSorted("events")
	s.finish()

	// 5. ... and whose file list can't be read at all.
	s = newFlowScenario(t, &out, "manual pick, file list error", func(p *flowProvider) {
		p.infoErr["er"] = errors.New("torrent info failed")
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("er"), ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.writeSorted("events")
	s.finish()

	waited := func(s *flowScenario) {
		s.repo.streamManager.findBest = func(_ context.Context, _ debrid.Provider, _ *anilist.CompleteAnime, _ int, onProgress func(string)) (*playbackTorrent, error) {
			onProgress("Checking subtitles…")
			return &playbackTorrent{
				torrent:      charTorrent("spa"),
				fileId:       "spa.mkv",
				waitLanguage: "Spanish",
				fallback:     &playbackTorrent{torrent: charTorrent("eng"), fileId: "eng.mkv"},
			}, nil
		}
	}

	// 6. The release in the profile's subtitle language makes no progress: the wait gives up and
	// the instantly available release starts instead (#54).
	s = newFlowScenario(t, &out, "language wait stalls, fallback starts", func(p *flowProvider) { close(p.gate("item-eng")) })
	waited(s)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true})
	s.hides(1)
	s.writeSorted("events")
	s.finish()

	// 7. ... or it is ready in time and plays.
	s = newFlowScenario(t, &out, "language wait, waited-for release ready in time", nil)
	waited(s)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true})
	s.settle("item-spa")
	s.flow.progressOf("item-spa") <- 40
	s.waitMessage("release… 40%")
	s.writeSorted("progress")
	close(s.provider.gate("item-spa"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 8. The server's built-in player gets the link; later it can't load the file and reports it
	// (#257): the start-failed hook frees the relayed lane.
	s = newFlowScenario(t, &out, "built-in player plays, then fails late", nil)
	s.withPlayer(&fakePlayer{})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("np"), FileId: "1", ClientId: "web", PlaybackType: PlaybackTypeNativePlayer})
	s.settle("item-np")
	close(s.provider.gate("item-np"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.player.mu.Lock()
	onFailed := s.player.onFailed
	s.player.mu.Unlock()
	require.NotNil(t, onFailed)
	onFailed()
	s.finish()

	// 9. The built-in player can't prepare the stream.
	s = newFlowScenario(t, &out, "built-in player can't prepare the stream", nil)
	s.withPlayer(&fakePlayer{playErr: errors.New("no playback info")})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("nq"), FileId: "1", ClientId: "web", PlaybackType: PlaybackTypeNativePlayer})
	s.settle("item-nq")
	close(s.provider.gate("item-nq"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 10. The user closed the built-in player while the release was being selected.
	s = newFlowScenario(t, &out, "built-in player closed while selecting", nil)
	s.withPlayer(&fakePlayer{closeAt: "begin"})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("nc"), FileId: "1", ClientId: "web", PlaybackType: PlaybackTypeNativePlayer})
	s.writeSorted("events")
	s.finish()

	// 11. A relayed start whose link fails: the start-failed hook frees the lane (#250).
	s = newFlowScenario(t, &out, "relayed, link fails", func(p *flowProvider) { p.fail["item-rf"] = errors.New("torrent is dead") })
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("rf"), FileId: "1", ClientId: "web"})
	s.settle("item-rf")
	close(s.provider.gate("item-rf"))
	s.until("after the failure", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 12. A direct start that a newer start of the same device replaced while it prepared
	// (#256), and one whose session ended for another reason (#263): neither takes a stream nor
	// overwrites the previous options.
	s = newFlowScenario(t, &out, "superseded and ended direct starts", nil)
	s.start(&StartStreamOptions{MediaId: 2, EpisodeNumber: 3, AniDBEpisode: "3", Torrent: charTorrent("cur"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-cur")
	s.startCtx(playback.WithViewerSession(context.Background(), "old", func() error { return playback.ErrStartSuperseded }),
		&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("old"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.startCtx(playback.WithViewerSession(context.Background(), "gone", func() error { return playback.ErrStartSessionEnded }),
		&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("gone"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.writeSorted("after the refused starts")
	close(s.provider.gate("item-cur"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 13. A plugin asks to check the file before it is played.
	s = newFlowScenario(t, &out, "plugin checks the stream file", nil)
	hook.GlobalHookManager.OnDebridSkipStreamCheck().BindFunc(func(e hook_resolver.Resolver) error {
		e.(*DebridSkipStreamCheckEvent).PreventDefault()
		return e.Next()
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("ck"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-ck")
	close(s.provider.gate("item-ck"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 14. A plugin takes the link instead of the player.
	s = newFlowScenario(t, &out, "plugin takes the link", nil)
	hook.GlobalHookManager.OnDebridSendStreamToMediaPlayer().BindFunc(func(e hook_resolver.Resolver) error {
		e.(*DebridSendStreamToMediaPlayerEvent).PreventDefault()
		return e.Next()
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("pl"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-pl")
	close(s.provider.gate("item-pl"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 15. The TV leaves while the service looks for the release's files.
	s = newFlowScenario(t, &out, "cancelled while the files are awaited, remove torrent", func(p *flowProvider) {
		p.pending["cw"] = []*debrid.TorrentItemFile{flowFile("x.mkv", 0)}
		p.after = 1 << 30
	})
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", Torrent: charTorrent("cw"), ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.waitMessage("find the release's files")
	fmt.Fprintf(&out, "CancelDirectStream: %v\n", s.repo.CancelDirectStream("tv-a", &CancelStreamOptions{RemoveTorrent: true}))
	s.hides(2)
	s.writeSorted("after cancel")
	s.finish()

	// 16. "noneAndAwait" cancelled while waiting: StartStream returns.
	s = newFlowScenario(t, &out, "noneAndAwait cancelled while waiting", nil)
	go func(p *flowProvider, repo *Repository) {
		for !p.isWaiting("item-aw") {
			time.Sleep(time.Millisecond)
		}
		repo.CancelDirectStream("tv-a", nil)
	}(s.flow, s.repo)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("aw"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeNoneAndAwait})
	s.hides(3)
	s.writeSorted("until StartStream returned")
	s.finish()

	golden := filepath.Join("testdata", "start_flow_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(golden, []byte(out.String()), 0o644))
		return
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), out.String(), "the stream start changed (golden file %s)", golden)
}
