package debridstream

// Characterization test of the debrid stream start, as a state machine (refactor step S-15,
// PR 3 of the grouped refactor). The TV starts and cancels debrid streams and follows them
// through the "debrid-stream-state" events, the external player link and the viewer sessions
// (which hear "resolving", "ready" and "failed"); this test locks, for each path of the start,
// every event with its receiver and payload, what the debrid service is asked to do, and the
// slots left behind, before the start is split into use cases and moves into the playback
// module. The expected sequences are a golden file in testdata/; regenerate it only on purpose:
//
//	go test ./internal/modules/playback/application/debridstream -run Characterization -update-golden

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// scriptedProvider answers each torrent's link when the test opens its gate: with a link, or
// with the error in fail. It records every call the stream start makes.
type scriptedProvider struct {
	fakeDebridProvider
	mu      sync.Mutex
	gates   map[string]chan struct{}
	waiting map[string]bool
	fail    map[string]error
	addErr  error
	calls   []string
}

func newScriptedProvider() *scriptedProvider {
	return &scriptedProvider{gates: map[string]chan struct{}{}, waiting: map[string]bool{}, fail: map[string]error{}}
}

func (p *scriptedProvider) GetSettings() debrid.Settings {
	return debrid.Settings{ID: "torbox", Name: "TorBox"}
}

func (p *scriptedProvider) call(s string) {
	p.mu.Lock()
	p.calls = append(p.calls, s)
	p.mu.Unlock()
}

func (p *scriptedProvider) gate(id string) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	g, ok := p.gates[id]
	if !ok {
		g = make(chan struct{})
		p.gates[id] = g
	}
	return g
}

func (p *scriptedProvider) isWaiting(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waiting[id]
}

func (p *scriptedProvider) AddTorrent(opts debrid.AddTorrentOptions) (string, error) {
	p.call(fmt.Sprintf("AddTorrent hash=%s file=%s", opts.InfoHash, opts.SelectFileId))
	if p.addErr != nil {
		return "", p.addErr
	}
	return "item-" + opts.InfoHash, nil
}

func (p *scriptedProvider) GetTorrentStreamUrl(ctx context.Context, opts debrid.StreamTorrentOptions, _ chan debrid.TorrentItem) (string, error) {
	p.call(fmt.Sprintf("GetTorrentStreamUrl id=%s file=%s", opts.ID, opts.FileId))
	g := p.gate(opts.ID)
	p.mu.Lock()
	p.waiting[opts.ID] = true
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-g:
	}
	p.mu.Lock()
	err := p.fail[opts.ID]
	p.mu.Unlock()
	if err != nil {
		return "", err
	}
	return "https://cdn.invalid/" + opts.ID + "/episode.mkv", nil
}

func (p *scriptedProvider) DeleteTorrent(id string) error {
	p.call("DeleteTorrent id=" + id)
	return nil
}

func (p *scriptedProvider) allCalls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.calls...)
}

func eventLine(t *testing.T, e recordedEvent) string {
	b, err := json.Marshal(e.payload)
	require.NoError(t, err)
	return fmt.Sprintf("to=%s %s %s", e.client, e.kind, b)
}

// streamScenario records one path of the stream start. Events sent while the start runs and the
// service prepares the link race with each other (the start returns while its goroutine
// works), so they are listed sorted; the events after the test opens the gate are in order.
type streamScenario struct {
	t        *testing.T
	repo     *Repository
	ws       *recordingWS
	provider *scriptedProvider
	obs      func() []observed
	out      *strings.Builder
	mark     int
}

func newStreamScenario(t *testing.T, out *strings.Builder, name string, setup func(*scriptedProvider)) *streamScenario {
	provider := newScriptedProvider()
	if setup != nil {
		setup(provider)
	}
	repo, ws, obs := newSessionTestRepo(t, provider)
	fmt.Fprintf(out, "## %s\n", name)
	return &streamScenario{t: t, repo: repo, ws: ws, provider: provider, obs: obs, out: out}
}

func (s *streamScenario) start(opts *StartStreamOptions) {
	err := s.repo.StartStream(context.Background(), opts)
	if err != nil {
		fmt.Fprintf(s.out, "StartStream error: %v\n", err)
	} else {
		s.out.WriteString("StartStream: ok\n")
	}
}

// settle waits until the service is asked for the link of id (the start's goroutine is
// waiting), then lists what was sent so far, sorted.
func (s *streamScenario) settle(id string) {
	waitFor(s.t, "the link request of "+id, func() bool { return s.provider.isWaiting(id) })
	s.writeSorted("while preparing")
}

func (s *streamScenario) writeSorted(title string) {
	all := s.ws.all()
	var lines []string
	for _, e := range all[s.mark:] {
		lines = append(lines, eventLine(s.t, e))
	}
	s.mark = len(all)
	sort.Strings(lines)
	fmt.Fprintf(s.out, "-- %s (sorted)\n", title)
	for _, l := range lines {
		s.out.WriteString(l + "\n")
	}
}

// until waits for an event and lists, in order, everything sent since the last list.
func (s *streamScenario) until(title string, cond func(recordedEvent) bool) {
	waitFor(s.t, title, func() bool {
		for _, e := range s.ws.all()[s.mark:] {
			if cond(e) {
				return true
			}
		}
		return false
	})
	all := s.ws.all()
	fmt.Fprintf(s.out, "-- %s\n", title)
	for _, e := range all[s.mark:] {
		s.out.WriteString(eventLine(s.t, e) + "\n")
	}
	s.mark = len(all)
}

func (s *streamScenario) finish() {
	s.out.WriteString("-- service calls\n")
	for _, c := range s.provider.allCalls() {
		s.out.WriteString(c + "\n")
	}
	s.out.WriteString("-- viewer session observer\n")
	for _, o := range s.obs() {
		fmt.Fprintf(s.out, "%s %s media=%d episode=%d title=%q\n", o.client, o.ev, o.info.MediaId, o.info.EpisodeNumber, o.info.MediaTitle)
	}
	clients := s.repo.DirectStreamClientIds()
	sort.Strings(clients)
	relayedURL, relayed := s.repo.GetStreamURL()
	fmt.Fprintf(s.out, "-- slots: direct=%v relayed=%v %s\n", clients, relayed, relayedURL)
	for _, c := range clients {
		u, _ := s.repo.GetStreamURLFor(c)
		fmt.Fprintf(s.out, "   %s url=%s\n", c, u)
	}
	s.out.WriteString("\n")
}

func isKind(kind string) func(recordedEvent) bool {
	return func(e recordedEvent) bool { return e.kind == kind }
}

func charTorrent(hash string) *hibiketorrent.AnimeTorrent {
	return &hibiketorrent.AnimeTorrent{Name: "Show - 01 [" + hash + "]", InfoHash: hash, MagnetLink: "magnet:?xt=urn:btih:" + hash}
}

func TestCharacterizationDebridStreamStart(t *testing.T) {
	var out strings.Builder

	// 1. The TV's direct play of a chosen file: the link goes only to that TV.
	s := newStreamScenario(t, &out, "direct play, file chosen (externalPlayerLink)", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("aaa"), FileId: "3", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-aaa")
	close(s.provider.gate("item-aaa"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 2. "none": the client only waits for the ready state.
	s = newStreamScenario(t, &out, "direct, playback type none", nil)
	s.start(&StartStreamOptions{MediaId: 2, EpisodeNumber: 4, AniDBEpisode: "4", Torrent: charTorrent("bbb"), FileId: "1", ClientId: "tv-b", PlaybackType: PlaybackTypeNone})
	s.settle("item-bbb")
	close(s.provider.gate("item-bbb"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 3. "noneAndAwait": StartStream returns only when the link is ready.
	s = newStreamScenario(t, &out, "direct, playback type noneAndAwait", nil)
	go func(p *scriptedProvider) {
		for !p.isWaiting("item-ccc") {
			time.Sleep(time.Millisecond)
		}
		close(p.gate("item-ccc"))
	}(s.provider)
	s.start(&StartStreamOptions{MediaId: 3, EpisodeNumber: 2, AniDBEpisode: "2", Torrent: charTorrent("ccc"), FileId: "1", ClientId: "tv-c", PlaybackType: PlaybackTypeNoneAndAwait})
	waitFor(t, "both loaders hidden", func() bool {
		n := 0
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader {
				n++
			}
		}
		return n >= 2
	})
	s.writeSorted("until StartStream returned and both loaders hid")
	s.finish()

	// 4. The service refuses the release.
	s = newStreamScenario(t, &out, "add torrent fails", func(p *scriptedProvider) { p.addErr = errors.New("too many active torrents") })
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("ddd"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.writeSorted("events")
	s.finish()

	// 5. The service fails to prepare the link.
	s = newStreamScenario(t, &out, "link fails", func(p *scriptedProvider) { p.fail["item-eee"] = errors.New("torrent is dead") })
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("eee"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-eee")
	close(s.provider.gate("item-eee"))
	s.until("after the failure", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 6. The TV leaves while the link is being prepared (back button): the release is removed.
	s = newStreamScenario(t, &out, "cancelled while preparing, remove torrent", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("fff"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-fff")
	fmt.Fprintf(&out, "CancelDirectStream: %v\n", s.repo.CancelDirectStream("tv-a", &CancelStreamOptions{RemoveTorrent: true}))
	waitFor(t, "the goroutine to stop", func() bool {
		n := 0
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader {
				n++
			}
		}
		return n >= 2
	})
	s.writeSorted("after cancel")
	fmt.Fprintf(&out, "CancelDirectStream again: %v\n", s.repo.CancelDirectStream("tv-a", nil))
	s.finish()

	// 7. A new episode on the same TV replaces its stream; another TV's stream stays.
	s = newStreamScenario(t, &out, "new episode replaces only the same client's stream", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("g1"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-g1")
	s.start(&StartStreamOptions{MediaId: 2, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("g2"), FileId: "1", ClientId: "tv-b", PlaybackType: PlaybackTypeExternalPlayer})
	s.settle("item-g2")
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 2, AniDBEpisode: "2", Torrent: charTorrent("g3"), FileId: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	// The replaced stream's goroutine stops (and hides its loader) on its own time.
	waitFor(t, "the replaced goroutine to stop", func() bool {
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader && e.client == "tv-a" {
				return true
			}
		}
		return false
	})
	s.settle("item-g3")
	close(s.provider.gate("item-g3"))
	waitFor(t, "the link of tv-a", func() bool { _, ok := s.ws.openURL("tv-a"); return ok })
	close(s.provider.gate("item-g2"))
	waitFor(t, "the link of tv-b", func() bool { _, ok := s.ws.openURL("tv-b"); return ok })
	waitFor(t, "the replaced goroutine to stop", func() bool {
		n := 0
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader {
				n++
			}
		}
		return n >= 3
	})
	s.writeSorted("after the links")
	s.finish()

	// 8. Auto-select picks a release in the profile's subtitle language that isn't ready; the
	// service fails it and the instantly available release starts instead (#54).
	s = newStreamScenario(t, &out, "auto-select, waited-for release fails, fallback starts", func(p *scriptedProvider) {
		p.fail["item-spa"] = errors.New("download stalled")
		close(p.gate("item-eng"))
	})
	s.repo.streamManager.findBest = func(_ context.Context, _ debrid.Provider, _ *anilist.CompleteAnime, _ int, onProgress func(string)) (*playbackTorrent, error) {
		onProgress("Checking subtitles…")
		return &playbackTorrent{
			torrent:      charTorrent("spa"),
			fileId:       "spa.mkv",
			waitLanguage: "Spanish",
			fallback:     &playbackTorrent{torrent: charTorrent("eng"), fileId: "eng.mkv"},
		}, nil
	}
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true})
	s.settle("item-spa")
	close(s.provider.gate("item-spa"))
	s.until("after the fallback link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 9. Auto-select finds nothing.
	s = newStreamScenario(t, &out, "auto-select fails", nil)
	s.repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
		return nil, errors.New("no torrents found")
	}
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true})
	s.writeSorted("events")
	s.finish()

	// 10. Manual selection without a release.
	s = newStreamScenario(t, &out, "manual selection without a torrent", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer})
	s.writeSorted("events")
	s.finish()

	// 11. The desktop media player (parked): a relayed stream, broadcast, that fails at the end.
	s = newStreamScenario(t, &out, "relayed, desktop media player (parked)", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("hhh"), FileId: "1", ClientId: "web", PlaybackType: PlaybackTypeDefault})
	s.settle("item-hhh")
	close(s.provider.gate("item-hhh"))
	s.until("after the link", isKind(events.HideIndefiniteLoader))
	s.finish()

	// 12. Relayed stream cancelled through the relayed cancel.
	s = newStreamScenario(t, &out, "relayed cancelled", nil)
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("iii"), FileId: "1", ClientId: "web", PlaybackType: PlaybackTypeDefault})
	s.settle("item-iii")
	s.repo.CancelStreamFor("web", &CancelStreamOptions{RemoveTorrent: true})
	waitFor(t, "the goroutine to stop", func() bool {
		n := 0
		for _, e := range s.ws.all() {
			if e.kind == events.HideIndefiniteLoader {
				n++
			}
		}
		return n >= 2
	})
	s.writeSorted("after cancel")
	s.finish()

	golden := filepath.Join("testdata", "stream_start_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(golden, []byte(out.String()), 0o644))
		return
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), out.String(), "the stream start changed (golden file %s)", golden)
}

// BenchmarkDirectStreamStart measures a direct debrid start from the request to the link sent to
// the client (the TV's start path), with a service that answers at once. Most of it is the start's
// fixed 150 ms pause after adding the release; it is here to compare a restructured start with
// main.
func BenchmarkDirectStreamStart(b *testing.B) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(b, provider)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		client := fmt.Sprintf("tv-%d", i)
		hash := fmt.Sprintf("h%d", i)
		close(provider.gate("item-" + hash))
		if err := repo.StartStream(context.Background(), &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent(hash), FileId: "1", ClientId: client, PlaybackType: PlaybackTypeExternalPlayer}); err != nil {
			b.Fatal(err)
		}
		for {
			if _, ok := ws.openURL(client); ok {
				break
			}
			time.Sleep(100 * time.Microsecond)
		}
	}
}
