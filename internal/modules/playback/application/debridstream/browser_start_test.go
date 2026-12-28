package debridstream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	profiles "seanime/internal/modules/profiles/contracts"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// browserPlayer is the direct stream manager with the browser's part (#100).
type browserPlayer struct {
	*fakePlayer
	activeClient string
}

func (b *browserPlayer) ActiveClient() (string, bool) { return b.activeClient, b.activeClient != "" }
func (b *browserPlayer) ShowOpening(clientId, step string) {
	b.rec(fmt.Sprintf("ShowOpening client=%s step=%q", clientId, step))
}
func (b *browserPlayer) AbortOpening(clientId string, err error) {
	b.rec(fmt.Sprintf("AbortOpening client=%s err=%v", clientId, err))
}
func (b *browserPlayer) WatchHLS(opts WatchHLSOptions) error {
	b.rec(fmt.Sprintf("WatchHLS client=%s session=%s url=%s episode=%s", opts.ClientID, opts.SessionID, opts.PlayURL, opts.AnidbEpisode))
	return nil
}

type fakeBrowserSessions struct {
	mu      sync.Mutex
	choices []BrowserChoice
	answer  BrowserChosen
	err     error
	ended   []string
}

func (f *fakeBrowserSessions) Choose(_ context.Context, c BrowserChoice) (BrowserChosen, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.choices = append(f.choices, c)
	if f.answer.Direct && !c.AllowDirect {
		return BrowserChosen{SessionID: "s-repackaged", PlayURL: "/repackaged"}, f.err
	}
	return f.answer, f.err
}
func (f *fakeBrowserSessions) End(id, client string) {
	f.mu.Lock()
	f.ended = append(f.ended, id+"/"+client)
	f.mu.Unlock()
}

// runBrowserStart runs a "browser" start to its end and returns the player's calls, the start's
// states and the choice the sessions got.
func runBrowserStart(t *testing.T, sessions *fakeBrowserSessions, active string) ([]string, []domain.StartState, BrowserChoice) {
	return runBrowserStartWith(t, sessions, active, nil, nil)
}

// fakeClaim is a relay claim that counts its claims and releases.
type fakeClaim struct {
	mu       sync.Mutex
	err      error
	claims   int
	releases int
}

func (c *fakeClaim) claim() (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.claims++
	if c.err != nil {
		return nil, c.err
	}
	return func() { c.mu.Lock(); c.releases++; c.mu.Unlock() }, nil
}

func (c *fakeClaim) counts() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims, c.releases
}

func runBrowserStartWith(t *testing.T, sessions *fakeBrowserSessions, active string, claim *fakeClaim, playErr error) ([]string, []domain.StartState, BrowserChoice) {
	t.Helper()
	_, player, states := runBrowserStartSetup(t, sessions, active, claim, playErr, nil)
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	require.NotEmpty(t, sessions.choices)
	return player.all(), states, sessions.choices[0]
}

// runBrowserStartSetup is runBrowserStartWith with a hook on the repository before the start
// (setup may be nil); it returns the scenario, the player and the start's states.
func runBrowserStartSetup(t *testing.T, sessions *fakeBrowserSessions, active string, claim *fakeClaim, playErr error, setup func(*Repository)) (*flowScenario, *browserPlayer, []domain.StartState) {
	t.Helper()
	var out strings.Builder
	s := newFlowScenario(t, &out, "browser", nil)
	s.repo.provider = mo.Some[debrid.Provider](s.flow)
	player := &browserPlayer{fakePlayer: &fakePlayer{open: true, playErr: playErr}, activeClient: active}
	s.player = player.fakePlayer
	s.repo.directStreamManager = player
	s.repo.browserSessions = sessions
	if setup != nil {
		setup(s.repo)
	}
	rec := &runRecorder{}
	s.repo.streamManager.onStartRun = rec.add
	profile := domain.ClientProfile{Preset: domain.PresetBrowser, HLS: domain.HLSMSE}
	ctx := playback.WithViewerSession(profiles.WithProfile(context.Background(), &profiles.Profile{ID: 5}), "vs-1", func() error { return nil })
	if claim != nil {
		ctx = playback.WithRelayClaim(ctx, claim.claim)
	}
	s.startCtx(ctx, &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("br"), FileId: "1",
		ClientId: "laptop", PlaybackType: PlaybackTypeBrowser, ClientProfile: &profile, Quality: "720p", Network: "tailnet", AudioTrack: 3,
		QualityByNetwork: map[string]string{"home": "original"}})
	s.settle("item-br")
	close(s.provider.gate("item-br"))
	waitFor(t, "the start's end", func() bool {
		run := rec.last()
		return run != nil && (run.state() == domain.StartReady || run.state().Ended())
	})
	var states []domain.StartState
	for _, st := range rec.last().steps() {
		states = append(states, st.To)
	}
	return s, player, states
}

func lastStates(states []domain.StartState, n int) []domain.StartState {
	if len(states) < n {
		return states
	}
	return states[len(states)-n:]
}

// A browser that can't play the file as it is gets its playback session's playlist: the start
// goes through choosing_path, the player is never asked to stop the relayed stream.
func TestBrowserStartPlaysTheSession(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s1", PlayURL: "/api/v1/playback/hls/s1/master.m3u8?token=T", Reason: "The audio is E-AC-3; the server converts it to AAC"}}
	calls, states, choice := runBrowserStart(t, sessions, "")
	require.Equal(t, []domain.StartState{domain.StartChoosingPath, domain.StartReady}, lastStates(states, 2))
	require.Equal(t, "laptop", choice.ClientID)
	require.Equal(t, "vs-1", choice.ViewerSessionID, "the request's viewer session reaches the choice")
	require.Equal(t, "720p", choice.Quality)
	require.Equal(t, "tailnet", choice.Network)
	require.EqualValues(t, 3, choice.AudioTrack, "the audio track asked for reaches the choice (plan §9.3)")
	require.Equal(t, map[string]string{"home": "original"}, choice.QualityByNetwork)
	require.True(t, choice.AllowDirect)
	require.Contains(t, choice.Link, "episode.mkv")
	joined := strings.Join(calls, "\n")
	require.Contains(t, joined, "WatchHLS client=laptop session=s1 url=/api/v1/playback/hls/s1/master.m3u8?token=T episode=1")
	require.NotContains(t, joined, "BeginOpen", "the relayed stream another device plays is left alone")
	require.NotContains(t, joined, "PlayDebridStream")
	require.Contains(t, calls[0], "ShowOpening client=laptop")
}

// A browser that plays the file as it is goes through the relay, as PR 1's player did.
func TestBrowserStartPlaysDirectly(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{Direct: true, Reason: "This device plays the file as it is"}}
	calls, states, _ := runBrowserStart(t, sessions, "laptop")
	require.Equal(t, []domain.StartState{domain.StartChoosingPath, domain.StartReady}, lastStates(states, 2))
	joined := strings.Join(calls, "\n")
	require.Contains(t, joined, "BeginOpen client=laptop")
	require.Contains(t, joined, "PlayDebridStream")
	require.NotContains(t, joined, "WatchHLS")
}

// While the relay serves another device, the choice may not pick the direct path.
func TestBrowserStartWhileTheRelayServesAnotherDevice(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s2", PlayURL: "/p"}}
	_, _, choice := runBrowserStart(t, sessions, "tv")
	require.False(t, choice.AllowDirect)
}

// A choice that fails closes the browser's player with its plain message and fails the start.
func TestBrowserStartFailure(t *testing.T) {
	sessions := &fakeBrowserSessions{err: errors.New("This server can't convert video right now, and this release's video (HEVC) can't play on this device. Pick another release.")}
	calls, states, _ := runBrowserStart(t, sessions, "")
	require.Equal(t, domain.StartFailed, states[len(states)-1])
	require.Contains(t, strings.Join(calls, "\n"), "AbortOpening client=laptop err=This server can't convert video right now")
}

// The relay's lane: the choice is made first, and only a direct choice takes the lane (a
// repackaged start never blocks another device's relayed start while it chooses). If the claim
// fails, the file is repackaged; the lane is given back when the relay can't load the file.
func TestBrowserStartClaimsTheRelay(t *testing.T) {
	t.Run("direct: claimed and kept", func(t *testing.T) {
		claim := &fakeClaim{}
		calls, _, choice := runBrowserStartWith(t, &fakeBrowserSessions{answer: BrowserChosen{Direct: true}}, "", claim, nil)
		require.True(t, choice.AllowDirect)
		c, r := claim.counts()
		require.Equal(t, 1, c)
		require.Zero(t, r)
		require.Contains(t, strings.Join(calls, "\n"), "PlayDebridStream")
	})
	t.Run("repackaged: the lane is never taken", func(t *testing.T) {
		claim := &fakeClaim{}
		runBrowserStartWith(t, &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s", PlayURL: "/p"}}, "", claim, nil)
		c, _ := claim.counts()
		require.Zero(t, c)
	})
	t.Run("another device took the lane: repackaged", func(t *testing.T) {
		claim := &fakeClaim{err: errors.New("busy")}
		sessions := &fakeBrowserSessions{answer: BrowserChosen{Direct: true}}
		calls, _, _ := runBrowserStartWith(t, sessions, "", claim, nil)
		sessions.mu.Lock()
		require.Len(t, sessions.choices, 2)
		require.False(t, sessions.choices[1].AllowDirect)
		sessions.mu.Unlock()
		joined := strings.Join(calls, "\n")
		require.Contains(t, joined, "WatchHLS client=laptop session=s-repackaged")
		require.NotContains(t, joined, "PlayDebridStream")
	})
	t.Run("the relay serves another device: no direct choice", func(t *testing.T) {
		claim := &fakeClaim{}
		_, _, choice := runBrowserStartWith(t, &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s", PlayURL: "/p"}}, "tv", claim, nil)
		require.False(t, choice.AllowDirect)
	})
	t.Run("the relay can't load the file: released", func(t *testing.T) {
		claim := &fakeClaim{}
		runBrowserStartWith(t, &fakeBrowserSessions{answer: BrowserChosen{Direct: true}}, "", claim, errors.New("no playback info"))
		waitFor(t, "the release", func() bool { _, r := claim.counts(); return r == 1 })
	})
}

// A browser start records the release and file it plays, asks for the OCR of its image subtitles
// and tells its session the file; "start again" of the same episode
// (reuseRelease: another audio track, a codec the browser failed on) takes them instead of running
// auto-select, which could pick another release whose tracks differ (step 13 review, MEDIUM 2).
func TestBrowserStartAgainReusesThePlayingRelease(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s1", PlayURL: "/api/v1/playback/hls/s1/master.m3u8?token=T"}}
	var out strings.Builder
	s := newFlowScenario(t, &out, "browser", nil)
	s.repo.provider = mo.Some[debrid.Provider](s.flow)
	player := &browserPlayer{fakePlayer: &fakePlayer{open: true}}
	s.player = player.fakePlayer
	s.repo.directStreamManager = player
	s.repo.browserSessions = sessions
	rec := &runRecorder{}
	s.repo.streamManager.onStartRun = rec.add
	// #100 §5: the start asks for the OCR of the file it plays (its identity and link).
	var ocrMu sync.Mutex
	var ocrFiles []domain.OCRFile
	var ocrLinks []string
	s.repo.SetOCRTrigger(func(_ context.Context, _ playback.StreamEvent, file domain.OCRFile, link string, _ []string) {
		ocrMu.Lock()
		defer ocrMu.Unlock()
		ocrFiles, ocrLinks = append(ocrFiles, file), append(ocrLinks, link)
	})
	profile := domain.ClientProfile{Preset: domain.PresetBrowser, HLS: domain.HLSMSE}
	ctx := playback.WithViewerSession(context.Background(), "vs-1", func() error { return nil })
	s.startCtx(ctx, &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("br"), FileId: "1",
		ClientId: "laptop", PlaybackType: PlaybackTypeBrowser, ClientProfile: &profile})
	s.settle("item-br")
	close(s.provider.gate("item-br"))
	waitFor(t, "the start's end", func() bool {
		run := rec.last()
		return run != nil && (run.state() == domain.StartReady || run.state().Ended())
	})

	ocrMu.Lock()
	require.Len(t, ocrFiles, 1)
	require.Equal(t, charTorrent("br").InfoHash, ocrFiles[0].InfoHash)
	require.Equal(t, "1", ocrFiles[0].FileID)
	require.NotEmpty(t, ocrFiles[0].Provider)
	require.Contains(t, ocrLinks[0], "episode.mkv")
	ocrMu.Unlock()
	sessions.mu.Lock()
	require.Equal(t, charTorrent("br").InfoHash, sessions.choices[0].File.InfoHash, "the session knows its file (its OCR tracks)")
	sessions.mu.Unlock()
	playing, ok := s.repo.PlayingFile("laptop")
	require.True(t, ok)
	require.Equal(t, "1", playing.FileID)

	sm := s.repo.streamManager
	again := &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, ClientId: "laptop", AutoSelect: true, ReuseRelease: true, AudioTrack: 3}
	require.True(t, sm.reuseRelease(again))
	require.False(t, again.AutoSelect, "no auto-select")
	require.Equal(t, charTorrent("br").InfoHash, again.Torrent.InfoHash)
	require.Equal(t, "1", again.FileId)

	other := &StartStreamOptions{MediaId: 1, EpisodeNumber: 2, ClientId: "laptop", AutoSelect: true, ReuseRelease: true}
	require.False(t, sm.reuseRelease(other), "another episode runs as asked")
	require.True(t, other.AutoSelect)
	tv := &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, ClientId: "tv", AutoSelect: true, ReuseRelease: true}
	require.False(t, sm.reuseRelease(tv), "another client's release isn't reused")
	plain := &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, ClientId: "laptop", AutoSelect: true}
	require.False(t, sm.reuseRelease(plain), "only when asked")
}
