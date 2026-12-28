package playbacksession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/playtoken"

	"github.com/stretchr/testify/require"
)

// --- fakes ---

type fakeSource struct {
	desc    domain.Source
	input   string
	failure error
	closed  atomic.Bool
}

func (f *fakeSource) Description() domain.Source             { return f.desc }
func (f *fakeSource) Metadata() *matroska.Metadata           { return &matroska.Metadata{Duration: 1440} }
func (f *fakeSource) Parser() matroska.Parser                { return nil }
func (f *fakeSource) Input() string                          { return f.input }
func (f *fakeSource) OpenReader() (io.ReadSeekCloser, error) { return nil, errors.New("no") }
func (f *fakeSource) Size() int64                            { return 1 << 30 }
func (f *fakeSource) Failure() error                         { return f.failure }
func (f *fakeSource) Close()                                 { f.closed.Store(true) }

type fakeSources struct {
	desc   domain.Source
	err    error
	mu     sync.Mutex
	opened []*fakeSource
	links  []string
}

func (f *fakeSources) Open(_ context.Context, id, link string) (Source, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &fakeSource{desc: f.desc, input: "http://127.0.0.1:1/source/" + id + "?k=FAKE"}
	f.opened = append(f.opened, s)
	f.links = append(f.links, link)
	return s, nil
}

func (f *fakeSources) last() *fakeSource {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened[len(f.opened)-1]
}

type fakeTranscoder struct {
	mu        sync.Mutex
	open      map[string]domain.Decision
	closed    []string
	openErr   error
	segErr    error
	openDelay time.Duration
	onSegment func(key string) error
}

func newFakeTranscoder() *fakeTranscoder { return &fakeTranscoder{open: map[string]domain.Decision{}} }

func (f *fakeTranscoder) Open(key, input string, _ domain.Source, d domain.Decision) error {
	if f.openErr != nil {
		return f.openErr
	}
	if f.openDelay > 0 {
		time.Sleep(f.openDelay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open[key] = d
	return nil
}
func (f *fakeTranscoder) has(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.open[key]
	return ok
}
func (f *fakeTranscoder) Master(_ context.Context, key, token string) (string, error) {
	if !f.has(key) {
		return "", ErrSessionEnded
	}
	return "#EXTM3U master " + key + " " + token, nil
}
func (f *fakeTranscoder) VideoIndex(_ context.Context, key, q, token string) (string, error) {
	return "#EXTM3U video " + q, nil
}
func (f *fakeTranscoder) AudioIndex(_ context.Context, key string, a int32, token string) (string, error) {
	return fmt.Sprintf("#EXTM3U audio %d", a), nil
}
func (f *fakeTranscoder) VideoSegment(_ context.Context, key, q string, seg int32) (string, error) {
	if f.onSegment != nil {
		if err := f.onSegment(key); err != nil {
			return "", err
		}
	}
	if f.segErr != nil {
		return "", f.segErr
	}
	return fmt.Sprintf("/tmp/%s/%s-%d.ts", key, q, seg), nil
}
func (f *fakeTranscoder) AudioSegment(_ context.Context, key string, a, seg int32) (string, error) {
	return fmt.Sprintf("/tmp/%s/a%d-%d.ts", key, a, seg), nil
}
func (f *fakeTranscoder) Qualities(string) []string   { return []string{"original"} }
func (f *fakeTranscoder) AudioIndexes(string) []int32 { return []int32{0} }
func (f *fakeTranscoder) Close(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.open, key)
	f.closed = append(f.closed, key)
}

type fakeChannel struct {
	mu     sync.Mutex
	seeks  []float64
	closed bool
	gens   *atomic.Int64
}

func (c *fakeChannel) Seek(t float64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seeks = append(c.seeks, t)
	return c.gens.Add(1)
}
func (c *fakeChannel) Close() { c.mu.Lock(); c.closed = true; c.mu.Unlock() }

type fakeSubtitles struct {
	mu       sync.Mutex
	channels []*fakeChannel
	ids      []string
}

func (f *fakeSubtitles) Start(clientID, playbackID string, _ Source, gens *atomic.Int64) SubtitleChannel {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := &fakeChannel{gens: gens}
	f.channels = append(f.channels, c)
	f.ids = append(f.ids, clientID+"/"+playbackID)
	return c
}

type recordingLogger struct {
	mu    sync.Mutex
	lines []DecisionLog
}

func (l *recordingLogger) Decision(d DecisionLog) {
	l.mu.Lock()
	l.lines = append(l.lines, d)
	l.mu.Unlock()
}

// --- fixtures ---

func h264(audio ...domain.AudioStream) domain.Source {
	for i := range audio {
		audio[i].Track = int64(i + 2)
	}
	return domain.Source{
		Container: domain.ContainerMatroska,
		Video: &domain.VideoStream{Track: 1, Codec: domain.VideoH264, Profile: domain.ProfileH264High, BitDepth: 8,
			Width: 1920, Height: 1080, CodecString: "avc1.640028"},
		Audio:       audio,
		Duration:    24 * time.Minute,
		BitrateKbps: 8800,
		Seek: domain.SeekIndex{VideoKeyframes: true, VideoCues: 720, LongestVideoGap: 2 * time.Second,
			VideoCueTimes: []time.Duration{0, 2 * time.Second, 4 * time.Second}},
	}
}

func chrome() domain.ClientProfile {
	return domain.ClientProfile{
		Preset:     domain.PresetBrowser,
		Containers: []domain.Container{domain.ContainerMatroska, domain.ContainerWebM, domain.ContainerMP4},
		Video: []domain.VideoSupport{{Codec: domain.VideoH264, MaxBitDepth: 10,
			Profiles: []domain.VideoProfile{domain.ProfileH264Main, domain.ProfileH264High}}},
		Audio:     []domain.AudioSupport{{Codec: domain.AudioAAC, MaxChannels: 6}},
		Subtitles: domain.SubtitleSupport{Text: true, ASS: true, Image: true},
		HLS:       domain.HLSMSE,
	}
}

type harness struct {
	svc     *Service
	sources *fakeSources
	tc      *fakeTranscoder
	subs    *fakeSubtitles
	logs    *recordingLogger
	now     time.Time
	nowMu   sync.Mutex
	tokens  *playtoken.Signer
}

func newHarness(t *testing.T, desc domain.Source) *harness {
	t.Helper()
	h := &harness{sources: &fakeSources{desc: desc}, tc: newFakeTranscoder(), subs: &fakeSubtitles{},
		logs: &recordingLogger{}, now: time.Unix(1_800_000_000, 0)}
	clock := func() time.Time { h.nowMu.Lock(); defer h.nowMu.Unlock(); return h.now }
	var err error
	h.tokens, err = playtoken.NewWithClock(clock)
	require.NoError(t, err)
	h.svc = New(Options{Sources: h.sources, Transcoder: h.tc, Subtitles: h.subs, Tokens: h.tokens, Logger: h.logs, Now: clock})
	t.Cleanup(h.svc.Close)
	return h
}

func (h *harness) advance(d time.Duration) { h.nowMu.Lock(); h.now = h.now.Add(d); h.nowMu.Unlock() }

func choose(t *testing.T, h *harness, quality string, n domain.Network, allowDirect bool) (Choice, error) {
	t.Helper()
	return h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", ViewerSessionID: "vs-1",
		Link: "https://debrid.example.invalid/dl?token=FAKE-DEBRID", Profile: chrome(), Quality: quality, Network: n, AllowDirect: allowDirect})
}

// chooseAway starts on the tailnet with a measured bandwidth (the owner's away-from-home upload is
// about 3.8 Mbps: Auto converts an 8.8 Mbps file).
func chooseAway(t *testing.T, h *harness, quality string, bandwidthKbps int, allowDirect bool) (Choice, error) {
	t.Helper()
	p := chrome()
	p.BandwidthKbps = bandwidthKbps
	return h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", ViewerSessionID: "vs-1",
		Link: "https://debrid.example.invalid/dl?token=FAKE-DEBRID", Profile: p, Quality: quality, Network: domain.NetworkTailnet, AllowDirect: allowDirect})
}

func playURLRev(t *testing.T, playURL string) int {
	t.Helper()
	_, r, ok := strings.Cut(playURL, "&r=")
	require.True(t, ok, playURL)
	n, err := strconv.Atoi(r)
	require.NoError(t, err)
	return n
}

func tokenOf(t *testing.T, playURL string) string {
	t.Helper()
	_, q, ok := strings.Cut(playURL, "?token=")
	require.True(t, ok, playURL)
	tok, _, _ := strings.Cut(q, "&")
	return tok
}

// --- tests ---

// A file the browser plays as it is: no session, the source is let go, the decision is logged.
func TestChooseDirect(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathDirect, c.Decision.Path)
	require.Nil(t, c.Session)
	require.NotNil(t, c.Metadata)
	require.True(t, h.sources.last().closed.Load())
	require.Empty(t, h.tc.open)
	require.Len(t, h.logs.lines, 1)
	line := h.logs.lines[0]
	require.Equal(t, domain.PathDirect, line.Path)
	require.Equal(t, domain.QualityOriginal, line.Quality)
	require.Equal(t, "browser", line.Preset)
	require.Equal(t, "mkv h264 high 8-bit 1920x1080, aac 2ch, 8800 kbps", line.Source)
	require.NotContains(t, fmt.Sprint(line), "FAKE-DEBRID")
}

// E-AC-3 that the browser can't play: a repackaging session with the audio converted, its side
// channel started at 0, a link signed for this viewer.
func TestChooseOpensASessionForAudioTheBrowserCantPlay(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathAudio, c.Decision.Path)
	require.NotNil(t, c.Session)
	id := c.Session.SessionID
	require.Len(t, id, 32)
	require.True(t, strings.HasPrefix(c.Session.PlayURL, HLSPrefix+id+"/master.m3u8?token="))
	require.True(t, h.tc.has(id+"-0"))
	require.False(t, h.sources.last().closed.Load())
	require.Equal(t, []string{"laptop/" + id}, h.subs.ids)
	require.Equal(t, []float64{0}, h.subs.channels[0].seeks)

	tok := tokenOf(t, c.Session.PlayURL)
	ans, err := h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: "laptop", Token: tok,
		Path: HLSPrefix + id + "/master.m3u8", Rest: "master.m3u8"})
	require.NoError(t, err)
	require.Contains(t, ans.Playlist, "master "+id+"-0")
	ans, err = h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: "laptop", Token: tok,
		Path: HLSPrefix + id + "/original/segment-12.ts", Rest: "original/segment-12.ts"})
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+id+"-0/original-12.ts", ans.File)
	ans, err = h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: "laptop", Token: tok,
		Path: HLSPrefix + id + "/audio/0/segment-3.ts", Rest: "audio/0/segment-3.ts"})
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+id+"-0/a0-3.ts", ans.File)
}

// Another audio track picked during direct play in a browser that plays only the first one it
// decodes (plan §9.3): the player starts again with that track, and the server repackages the
// file so the browser plays it, instead of playing the first track directly.
func TestChooseAnotherAudioTrackRepackages(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true, Language: "jpn"},
		domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Language: "eng"}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathDirect, c.Decision.Path, "the first track plays directly")

	c, err = h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", ViewerSessionID: "vs-1",
		Link: "https://debrid.example.invalid/dl", Profile: chrome(), Network: domain.NetworkLAN, AllowDirect: true, AudioTrack: 3})
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, c.Decision.Path)
	require.EqualValues(t, 3, c.Decision.Audio.Track)
	require.NotNil(t, c.Session)

	_, err = h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", Link: "x", Profile: chrome(),
		Network: domain.NetworkLAN, AllowDirect: true, AudioTrack: 9})
	require.Error(t, err, "a track the file doesn't have")
}

// A quality picked at home isn't used away (step 13 review, MEDIUM 1): the original picked on the
// LAN would stall on the tailnet, so away the server's default (Auto) applies unless the person
// picked a quality away too.
func TestQualityPickedAtHomeIsntUsedAway(t *testing.T) {
	h := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}), &fakeBudget{})
	start := func(n domain.Network, picks map[string]string) domain.Quality {
		c, err := h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", Link: "x", Profile: chrome(),
			Network: n, AllowDirect: true, QualityByNetwork: picks})
		require.NoError(t, err)
		return c.Decision.Quality
	}
	home := map[string]string{"home": "original"}
	require.Equal(t, domain.QualityOriginal, start(domain.NetworkLAN, home))
	require.Equal(t, domain.QualityAuto, start(domain.NetworkTailnet, home))
	require.Equal(t, domain.Quality480p, start(domain.NetworkTailnet, map[string]string{"home": "original", "away": "480p"}))
}

// The OCR of a session's image track (#100 §5, "recognise now"): only its own viewer, only an
// image track of its own file, with the file's identity and a reader of it.
func TestOCRSourceOfASession(t *testing.T) {
	desc := h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true})
	desc.Subtitles = []domain.SubtitleStream{
		{Track: 5, Kind: domain.SubtitleImage, Language: "eng"},
		{Track: 6, Kind: domain.SubtitleText, Language: "eng"},
	}
	h := newHarness(t, desc)
	file := domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "1"}
	c, err := h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", Link: "x", Profile: chrome(),
		Network: domain.NetworkLAN, AllowDirect: true, File: file})
	require.NoError(t, err)
	id := c.Session.SessionID

	f, open, sub, err := h.svc.OCRSource(id, "laptop", 5)
	require.NoError(t, err)
	require.Equal(t, file, f)
	require.NotNil(t, open)
	require.EqualValues(t, 5, sub.Track)
	got, ok := h.svc.SessionFile(id, "laptop")
	require.True(t, ok)
	require.Equal(t, file, got)

	_, _, _, err = h.svc.OCRSource(id, "tv", 5)
	require.ErrorIs(t, err, ErrSessionEnded, "another viewer")
	_, _, _, err = h.svc.OCRSource(id, "laptop", 6)
	require.ErrorIs(t, err, ErrNotFound, "a text track")
	_, _, _, err = h.svc.OCRSource(id, "laptop", 9)
	require.ErrorIs(t, err, ErrNotFound, "not in the file")
	_, ok = h.svc.SessionFile(id, "tv")
	require.False(t, ok)
	v, err := h.svc.Get(id, "laptop")
	require.NoError(t, err)
	require.Equal(t, file, v.File, "the view carries the file (its OCR tracks)")
}

// The links of a session work only for the viewer that opened it, with its token, on its own
// paths; unknown qualities, tracks and segment names are not found, and nothing from the path
// reaches the converter.
func TestServeRefusesWhatIsntThisViewersSession(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID
	tok := tokenOf(t, c.Session.PlayURL)
	other := h.tokens.Sign("another-session", "laptop", HLSPrefix+"another-session/", time.Hour)

	serve := func(client, token, rest string) error {
		_, err := h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: client, Token: token,
			Path: HLSPrefix + id + "/" + rest, Rest: rest})
		return err
	}
	for name, err := range map[string]error{
		"another viewer":           serve("tv", tok, "master.m3u8"),
		"another session's token":  serve("laptop", other, "master.m3u8"),
		"no token":                 serve("laptop", "", "master.m3u8"),
		"a token from the old way": serve("laptop", "abc", "master.m3u8"),
	} {
		var coded *Error
		require.ErrorAs(t, err, &coded, name)
		require.Equal(t, CodeSessionEnded, coded.Code, name)
		require.Equal(t, http.StatusNotFound, coded.Status, name)
	}
	for _, rest := range []string{"720p/index.m3u8", "original/segment-1234567.ts", "original/segment-1.mp4",
		"original/segment--1.ts", "audio/1/index.m3u8", "audio/x/index.m3u8", "audio/0/x/segment-1.ts", ""} {
		require.ErrorIs(t, serve("laptop", tok, rest), ErrNotFound, rest)
	}
	for _, rest := range []string{"../etc/passwd", "audio/0/../../x", "original/../master.m3u8"} {
		require.Error(t, serve("laptop", tok, rest), rest) // the token covers no path that climbs out
	}
}

// Over the tailnet or the internet a start without a quality is on Auto. With the bandwidth
// unknown, Auto plays the original copied into a session (no conversion needed, so no notice);
// with a measured bandwidth too low for it and no encoder (step 12) it steps down to the
// original when the device plays it, with a notice. A file the device can't play at all answers
// CONVERSION_UNAVAILABLE in plain words.
func TestDefaultQualityAndStepDown(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}))
	c, err := choose(t, h, "", domain.NetworkTailnet, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, c.Decision.Path, "Auto's original is a session, so it can step down")
	require.Equal(t, domain.QualityAuto, c.Decision.Quality)
	require.Empty(t, c.Notice)
	require.NotNil(t, c.Session)
	require.Equal(t, domain.NetworkTailnet, h.logs.lines[0].Network)

	c, err = chooseAway(t, h, "", 3800, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathDirect, c.Decision.Path)
	require.Equal(t, domain.QualityOriginal, c.Decision.Quality)
	require.Equal(t, noticeUnavailable, c.Notice, "no conversion budget: the original, with the notice")

	_, err = choose(t, h, "4k", domain.NetworkLAN, true)
	var coded *Error
	require.ErrorAs(t, err, &coded)
	require.Equal(t, http.StatusBadRequest, coded.Status)

	hevc := h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true})
	hevc.Video = &domain.VideoStream{Track: 1, Codec: domain.VideoHEVC, Profile: domain.ProfileHEVCMain10, BitDepth: 10, Width: 1920, Height: 1080}
	h2 := newHarness(t, hevc)
	_, err = choose(t, h2, "", domain.NetworkLAN, true)
	require.ErrorAs(t, err, &coded)
	require.Equal(t, CodeConversionUnavailable, coded.Code)
	require.Equal(t, http.StatusServiceUnavailable, coded.Status)
	require.Contains(t, coded.Message, "can't play on this device")
	require.True(t, h2.sources.last().closed.Load(), "the source is let go")
}

// When the server's direct relay serves another device, a file the browser could play directly
// is repackaged instead.
func TestNoDirectRelayMeansRepackaging(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, false)
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, c.Decision.Path)
	require.NotNil(t, c.Session)
}

// An expired or unreadable link answers in plain words, never with the link.
func TestSourceErrors(t *testing.T) {
	h := newHarness(t, h264())
	h.sources.err = fmt.Errorf("%w (HTTP 410)", ErrSourceExpired)
	_, err := choose(t, h, "", domain.NetworkLAN, true)
	var coded *Error
	require.ErrorAs(t, err, &coded)
	require.Equal(t, CodeSourceExpired, coded.Code)
	require.Equal(t, http.StatusGone, coded.Status)
	h.sources.err = fmt.Errorf("%w: the connection failed", ErrSourceUnreadable)
	_, err = choose(t, h, "", domain.NetworkLAN, true)
	require.ErrorAs(t, err, &coded)
	require.Equal(t, CodeSourceUnreadable, coded.Code)
	require.NotContains(t, coded.Message, "debrid")

	// A link that expires while playing: the segment request says so.
	h2 := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
	c, err := choose(t, h2, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	h2.sources.last().failure = ErrSourceExpired
	h2.tc.segErr = errors.New("ffmpeg failed")
	id := c.Session.SessionID
	_, err = h2.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: "laptop", Token: tokenOf(t, c.Session.PlayURL),
		Path: HLSPrefix + id + "/original/segment-1.ts", Rest: "original/segment-1.ts"})
	require.ErrorAs(t, err, &coded)
	require.Equal(t, CodeSourceExpired, coded.Code)
}

// A session ends after a minute without requests (GET keeps it), on DELETE and with its viewer;
// ending it closes the converter's session, the side channel and the source, and its links stop
// working.
func TestSessionLifetime(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID

	h.advance(50 * time.Second)
	_, err = h.svc.Get(id, "laptop")
	require.NoError(t, err, "GET keeps it alive")
	h.advance(50 * time.Second)
	h.svc.EndIdle()
	_, err = h.svc.Get(id, "laptop")
	require.NoError(t, err)
	_, err = h.svc.Get(id, "tv")
	require.Error(t, err, "another viewer can't see it")

	h.advance(IdleLifetime)
	h.svc.EndIdle()
	_, err = h.svc.Get(id, "laptop")
	var coded *Error
	require.ErrorAs(t, err, &coded)
	require.Equal(t, CodeSessionEnded, coded.Code)
	require.False(t, h.tc.has(id+"-0"))
	require.True(t, h.sources.last().closed.Load())
	require.True(t, h.subs.channels[0].closed)

	c2, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	require.Error(t, h.svc.Delete(c2.Session.SessionID, "tv"), "only its viewer ends it")
	require.NoError(t, h.svc.Delete(c2.Session.SessionID, "laptop"))
	require.ErrorIs(t, h.svc.Delete(c2.Session.SessionID, "laptop"), ErrSessionEnded)

	c3, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	h.svc.EndForClient("laptop")
	require.False(t, h.svc.Has("laptop", c3.Session.SessionID))
}

// A patch decides again for the same file: the converter's session is reopened under a new key
// (the old one is refused from then on), the side channel goes on with the same playback id.
func TestPatchReopensTheSession(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true},
		domain.AudioStream{Codec: domain.AudioAAC, Channels: 2}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID
	track := int64(3)
	v, err := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{AudioTrack: &track})
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, v.Decision.Path, "the AAC track only needs repackaging")
	require.EqualValues(t, 3, v.Decision.Audio.Track)
	require.True(t, h.tc.has(id+"-1"))
	require.False(t, h.tc.has(id+"-0"))
	require.Contains(t, v.PlayURL, "&r=1")
	require.Len(t, h.subs.channels, 1, "the same side channel")

	bad := "8k"
	_, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &bad})
	require.Error(t, err)
	_, err = h.svc.Patch(context.Background(), id, "tv", PatchRequest{AudioTrack: &track})
	require.ErrorIs(t, err, ErrSessionEnded)

	h.svc.Seek("laptop", id, 600)
	h.svc.Seek("tv", id, 5)
	require.Equal(t, []float64{0, 600}, h.subs.channels[0].seeks)
}

func TestSegmentNumber(t *testing.T) {
	for name, want := range map[string]int32{"segment-0.ts": 0, "segment-123456.ts": 123456} {
		n, ok := segmentNumber(name)
		require.True(t, ok, name)
		require.Equal(t, want, n)
	}
	for _, name := range []string{"segment-.ts", "segment-1234567.ts", "segment-1.ts.ts", "segment-+1.ts", "x-1.ts", "segment-1"} {
		_, ok := segmentNumber(name)
		require.False(t, ok, name)
	}
}

func (f *fakeTranscoder) openKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.open {
		keys = append(keys, k)
	}
	return keys
}

// Concurrent patches of one session run one after the other: no data race on the session's
// request, each closes the key it replaced, and once the session ends no converter key is left
// open. Before, two patches could both close the same old key and leak another (run with -race).
func TestConcurrentPatches(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true},
		domain.AudioStream{Codec: domain.AudioAAC, Channels: 2}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID
	h.tc.openDelay = 2 * time.Millisecond
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			track := int64(2 + i%2)
			_, _ = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{AudioTrack: &track})
		}()
	}
	wg.Wait()
	require.Len(t, h.tc.openKeys(), 1, "exactly the session's current key is open")
	v, err := h.svc.Get(id, "laptop")
	require.NoError(t, err)
	// A patch that asks for the track already playing keeps the session (LOW 3), so the session
	// was reopened once per change of track: between 1 and 20 times, and its key is the open one.
	rev := playURLRev(t, v.PlayURL)
	require.True(t, rev >= 1 && rev <= 20, "r=%d", rev)
	require.Equal(t, []string{fmt.Sprintf("%s-%d", id, rev)}, h.tc.openKeys())
	require.NoError(t, h.svc.Delete(id, "laptop"))
	require.Empty(t, h.tc.openKeys(), "nothing is left open after the session ends")
}

// A session whose viewer ends while it is being chosen never leaves its side channel or its
// converter key open, and Choose never hands out a link of an ended session (run with -race).
func TestChooseRacingWithTheViewersEnd(t *testing.T) {
	for range 50 {
		h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					h.svc.EndForClient("laptop")
				}
			}
		}()
		c, err := choose(t, h, "", domain.NetworkLAN, true)
		close(stop)
		wg.Wait()
		if err != nil {
			require.Empty(t, h.tc.openKeys())
			for _, ch := range h.subs.channels {
				ch.mu.Lock()
				require.True(t, ch.closed, "the side channel of an ended session is closed")
				ch.mu.Unlock()
			}
			continue
		}
		h.svc.EndForClient("laptop")
		require.False(t, h.svc.Has("laptop", c.Session.SessionID))
		require.Empty(t, h.tc.openKeys())
		for _, ch := range h.subs.channels {
			ch.mu.Lock()
			require.True(t, ch.closed)
			ch.mu.Unlock()
		}
	}
}

// A segment request that raced with a patch (its key was replaced) gets a retryable answer, not
// "this playback ended"; any other converter failure is a plain message without its raw text.
func TestServeAnswersDuringAPatchAndOnFailures(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true},
		domain.AudioStream{Codec: domain.AudioAAC, Channels: 2}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID
	tok := tokenOf(t, c.Session.PlayURL)
	segment := func() error {
		_, err := h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: "laptop", Token: tok,
			Path: HLSPrefix + id + "/original/segment-4.ts", Rest: "original/segment-4.ts"})
		return err
	}
	once := sync.Once{}
	h.tc.onSegment = func(key string) error {
		var patched bool
		once.Do(func() {
			track := int64(3)
			_, perr := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{AudioTrack: &track})
			require.NoError(t, perr)
			patched = true
		})
		if patched {
			return ErrSessionEnded // the converter closed the old key under this request
		}
		return nil
	}
	var coded *Error
	require.ErrorAs(t, segment(), &coded)
	require.Equal(t, CodePlaybackChanged, coded.Code)
	require.True(t, coded.Retryable)
	require.NoError(t, segment(), "the next request uses the new key")

	h.tc.onSegment = nil
	h.tc.segErr = errors.New("ffmpeg exited: /tmp/streams/abc/segment-original-4.ts: No space left")
	require.ErrorAs(t, segment(), &coded)
	require.Equal(t, CodeSegmentFailed, coded.Code)
	require.True(t, coded.Retryable)
	require.NotContains(t, coded.Message, "/tmp")
}

// fakeBudget answers Acquire with err (nil: a slot) and records the calls.
type fakeBudget struct {
	mu       sync.Mutex
	err      error
	waits    []bool
	held     map[string]bool
	releases int
}

func (f *fakeBudget) Acquire(_ context.Context, id string, wait bool, onQueue func(int)) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waits = append(f.waits, wait)
	if f.err != nil {
		return nil, f.err
	}
	if f.held == nil {
		f.held = map[string]bool{}
	}
	f.held[id] = true
	if onQueue != nil {
		onQueue(0)
	}
	var once sync.Once
	return func() {
		once.Do(func() { f.mu.Lock(); delete(f.held, id); f.releases++; f.mu.Unlock() })
	}, nil
}

func (f *fakeBudget) holding() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.held) }

func hevc10() domain.Source {
	s := h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true})
	s.Video = &domain.VideoStream{Track: 1, Codec: domain.VideoHEVC, Profile: domain.ProfileHEVCMain10, BitDepth: 10, Width: 1920, Height: 1080}
	return s
}

func withBudget(t *testing.T, desc domain.Source, b *fakeBudget) *harness {
	t.Helper()
	h := newHarness(t, desc)
	h.svc.Close()
	clock := func() time.Time { h.nowMu.Lock(); defer h.nowMu.Unlock(); return h.now }
	h.svc = New(Options{Sources: h.sources, Transcoder: h.tc, Subtitles: h.subs, Tokens: h.tokens, Logger: h.logs, Now: clock, Budget: b})
	t.Cleanup(h.svc.Close)
	return h
}

// When the original plays on the device and no conversion can start, the original plays with
// the plan's notice; the start never queues for it (plan §4.4's table, left column).
func TestConversionStepsDownToTheOriginal(t *testing.T) {
	for err, notice := range map[error]string{
		ErrConversionBusy: noticeBusy,
		ErrConversionHot:  noticeHot,
		fmt.Errorf("%w: no GPU", ErrConversionUnavailable): noticeUnavailable,
	} {
		b := &fakeBudget{err: err}
		h := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}), b)
		c, cerr := choose(t, h, "720p", domain.NetworkTailnet, true)
		require.NoError(t, cerr)
		require.Equal(t, domain.PathDirect, c.Decision.Path)
		require.Equal(t, notice, c.Notice)
		require.Equal(t, []bool{false}, b.waits, "no queue when the original plays")
		require.Equal(t, notice, h.logs.lines[len(h.logs.lines)-1].Notice)
	}
}

// A patch whose decision is the session's own keeps the session as it is: the same converter key
// and link, so the player doesn't reload (step 13 review, LOW 3). Before, every patch reopened
// the session, so Auto asking again while the server was still busy reloaded the episode for
// nothing.
func TestPatchWithTheSameDecisionKeepsTheSession(t *testing.T) {
	b := &fakeBudget{err: ErrConversionBusy}
	h := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}), b)
	c, err := chooseAway(t, h, "auto", 3800, false)
	require.NoError(t, err)
	require.Equal(t, noticeBusy, c.Notice, "stepped down to the original")
	id := c.Session.SessionID

	auto := "auto"
	v, err := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto})
	require.NoError(t, err)
	require.Equal(t, noticeBusy, v.Notice, "still busy")
	require.Contains(t, v.PlayURL, "&r=0", "the same link")
	require.True(t, h.tc.has(id+"-0"))
	require.False(t, h.tc.has(id+"-1"), "not reopened")

	// Once a slot is free, the same request changes the decision and reopens the session.
	b.mu.Lock()
	b.err = nil
	b.mu.Unlock()
	v, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, v.Decision.Path)
	require.Contains(t, v.PlayURL, "&r=1")
	require.True(t, h.tc.has(id+"-1"))
}

// When the device can't play the original, the start waits in the queue; when no slot comes, or
// it's too hot, or there's no GPU: a plain error (plan §4.4's table, right column).
func TestConversionWithoutAnOriginalToFallBackTo(t *testing.T) {
	b := &fakeBudget{}
	h := withBudget(t, hevc10(), b)
	var ahead atomic.Int32
	ahead.Store(-1)
	c, err := h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", Link: "https://x.invalid/a", Profile: chrome(),
		Network: domain.NetworkLAN, AllowDirect: true, OnQueue: func(n int) { ahead.Store(int32(n)) }})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, c.Decision.Path)
	require.Equal(t, []bool{true}, b.waits, "it queues")
	require.EqualValues(t, 0, ahead.Load(), "the queue's position reaches the start")
	require.Equal(t, 1, b.holding())
	require.True(t, h.tc.has(c.Session.SessionID+"-0"))

	// Ending the session frees its slot.
	require.NoError(t, h.svc.Delete(c.Session.SessionID, "laptop"))
	require.Zero(t, b.holding())

	for err, code := range map[error]string{
		ErrConversionBusy: CodeTranscodeBusy,
		ErrConversionHot:  CodeServerTooHot,
		fmt.Errorf("%w: no GPU", ErrConversionUnavailable): CodeConversionUnavailable,
	} {
		h := withBudget(t, hevc10(), &fakeBudget{err: err})
		_, cerr := choose(t, h, "", domain.NetworkLAN, true)
		var coded *Error
		require.ErrorAs(t, cerr, &coded)
		require.Equal(t, code, coded.Code)
		require.Equal(t, http.StatusServiceUnavailable, coded.Status)
		require.True(t, h.sources.last().closed.Load())
	}
}

// A session switching qualities keeps one conversion slot; moving to the original frees it.
func TestPatchKeepsOneConversionSlot(t *testing.T) {
	b := &fakeBudget{}
	h := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}), b)
	c, err := chooseAway(t, h, "720p", 3800, false)
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, c.Decision.Path)
	id := c.Session.SessionID
	q := "480p"
	_, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &q})
	require.NoError(t, err)
	require.Equal(t, 1, b.holding())
	q = "original"
	v, err := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &q})
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, v.Decision.Path)
	require.Zero(t, b.holding(), "the original needs no slot")
	q = "auto"
	_, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &q})
	require.NoError(t, err)
	require.Equal(t, 1, b.holding())
	h.svc.EndForClient("laptop")
	require.Zero(t, b.holding())
}

// Auto with the bandwidth unknown plays the original copied, holding no conversion slot; when the
// player says it stalled, Auto converts (the session keeps that: asking Auto again doesn't go
// back to the original); with no slot free then, the original goes on with the busy notice and
// the 30 s retry converts once one frees.
func TestAutoOriginalStallStepsDownToAConvertedTier(t *testing.T) {
	b := &fakeBudget{}
	src := h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true})
	src.BitrateKbps = 5000
	h := withBudget(t, src, b)
	c, err := choose(t, h, "", domain.NetworkTailnet, true)
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, c.Decision.Path)
	require.Equal(t, domain.QualityAuto, c.Decision.Quality)
	require.Zero(t, b.holding(), "the original needs no slot")
	id := c.Session.SessionID

	auto := "auto"
	v, err := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto, OriginalStalled: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, v.Decision.Path)
	require.Equal(t, domain.QualityAuto, v.Decision.Quality)
	require.Equal(t, domain.Quality720p, v.Decision.Video.StartTier, "below the original's 5 Mbps")
	require.Contains(t, v.PlayURL, "&r=1", "reopened: the player reloads")
	require.Equal(t, 1, b.holding())

	v, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, v.Decision.Path, "Auto stays converted once the original stalled")
	require.Contains(t, v.PlayURL, "&r=1", "the same decision: not reopened")

	// No slot when it stalls: the original goes on, with the notice the player retries on.
	b2 := &fakeBudget{err: ErrConversionBusy}
	h2 := withBudget(t, src, b2)
	c, err = choose(t, h2, "", domain.NetworkTailnet, true)
	require.NoError(t, err)
	id = c.Session.SessionID
	v, err = h2.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto, OriginalStalled: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, v.Decision.Path)
	require.Equal(t, domain.QualityOriginal, v.Decision.Quality)
	require.Equal(t, noticeBusy, v.Notice)
	b2.mu.Lock()
	b2.err = nil
	b2.mu.Unlock()
	v, err = h2.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &auto})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, v.Decision.Path, "the retry converts: the stall is remembered")
}

// Review of #376: picking Auto (or Original) in the menu while the session plays the original
// copied changes only the labels: the same stream, so the session isn't reopened and the player
// doesn't reload. A stall whose conversion has no slot keeps the copied stream too, with the
// notice.
func TestPatchBetweenAutoAndOriginalOnTheSameCopyKeepsTheSession(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}))
	c, err := choose(t, h, "", domain.NetworkTailnet, true)
	require.NoError(t, err)
	require.Equal(t, domain.QualityAuto, c.Decision.Quality)
	id := c.Session.SessionID
	for _, q := range []string{"original", "auto", "original"} {
		q := q
		v, err := h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: &q})
		require.NoError(t, err)
		require.Equal(t, domain.PathRemux, v.Decision.Path)
		require.Equal(t, domain.Quality(q), v.Decision.Quality, "the label follows the pick")
		require.Contains(t, v.PlayURL, "&r=0", "not reopened")
	}
	require.True(t, h.tc.has(id+"-0"))
	require.False(t, h.tc.has(id+"-1"))

	b := &fakeBudget{err: ErrConversionBusy}
	h2 := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true}), b)
	c, err = choose(t, h2, "", domain.NetworkTailnet, true)
	require.NoError(t, err)
	auto := "auto"
	v, err := h2.svc.Patch(context.Background(), c.Session.SessionID, "laptop", PatchRequest{Quality: &auto, OriginalStalled: true})
	require.NoError(t, err)
	require.Equal(t, noticeBusy, v.Notice)
	require.Contains(t, v.PlayURL, "&r=0", "the copied stream goes on")
}

// Test-server run (#100, HIGH): a session started without a slot kept a stand-in "release", so a
// later patch to a converted quality took a slot and dropped it: closing the player left the
// slot held until a restart ("converting other videos" for every later start). Each path now
// gives the slot back exactly once.
func TestConversionSlotIsGivenBackOnEveryPath(t *testing.T) {
	eac3 := h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true})
	q := func(s string) *string { return &s }

	t.Run("original (audio converted), then 720p, then the player closes", func(t *testing.T) {
		b := &fakeBudget{}
		h := withBudget(t, eac3, b)
		c, err := choose(t, h, "original", domain.NetworkLAN, true)
		require.NoError(t, err)
		require.Equal(t, domain.PathAudio, c.Decision.Path)
		require.Zero(t, b.holding())
		v, err := h.svc.Patch(context.Background(), c.Session.SessionID, "laptop", PatchRequest{Quality: q("720p")})
		require.NoError(t, err)
		require.Equal(t, domain.PathFull, v.Decision.Path)
		require.Equal(t, 1, b.holding())
		require.NoError(t, h.svc.Delete(c.Session.SessionID, "laptop"))
		require.Zero(t, b.holding(), "the slot is given back when the session ends")
	})

	t.Run("Auto stepped down, upgraded by the 30 s retry, then idle", func(t *testing.T) {
		b := &fakeBudget{err: ErrConversionBusy}
		h := withBudget(t, eac3, b)
		c, err := chooseAway(t, h, "auto", 3800, true)
		require.NoError(t, err)
		require.Equal(t, noticeBusy, c.Notice)
		b.mu.Lock()
		b.err = nil
		b.mu.Unlock()
		v, err := h.svc.Patch(context.Background(), c.Session.SessionID, "laptop", PatchRequest{Quality: q("auto")})
		require.NoError(t, err)
		require.Equal(t, domain.PathFull, v.Decision.Path)
		require.Equal(t, 1, b.holding())
		h.advance(IdleLifetime)
		h.svc.EndIdle()
		require.Zero(t, b.holding())
	})

	t.Run("converted, then back to the original, then converted again", func(t *testing.T) {
		b := &fakeBudget{}
		h := withBudget(t, eac3, b)
		c, err := chooseAway(t, h, "720p", 3800, false)
		require.NoError(t, err)
		id := c.Session.SessionID
		_, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: q("original")})
		require.NoError(t, err)
		require.Zero(t, b.holding(), "a plan without conversion frees it")
		_, err = h.svc.Patch(context.Background(), id, "laptop", PatchRequest{Quality: q("480p")})
		require.NoError(t, err)
		require.Equal(t, 1, b.holding())
		h.svc.Close()
		require.Zero(t, b.holding())
	})
}

// Patches and ends racing on many sessions leave no slot held (run with -race).
func TestConversionSlotsRace(t *testing.T) {
	b := &fakeBudget{}
	h := withBudget(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}), b)
	var wg sync.WaitGroup
	for i := range 8 {
		client := fmt.Sprintf("c%d", i)
		c, err := h.svc.Choose(context.Background(), ChooseRequest{ClientID: client, Link: "x", Profile: chrome(),
			Quality: "original", Network: domain.NetworkLAN, AllowDirect: true})
		require.NoError(t, err)
		id := c.Session.SessionID
		for j, quality := range []string{"720p", "original", "480p", "auto", "1080p"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				qq := quality
				_, _ = h.svc.Patch(context.Background(), id, client, PatchRequest{Quality: &qq})
				if j == 4 {
					_ = h.svc.Delete(id, client)
				}
			}()
		}
	}
	wg.Wait()
	h.svc.Close()
	require.Zero(t, b.holding())
}

// Batch 4 (#100): direct play that stalled starts again on Auto with the stall said: Auto converts
// at once (not the copied original), starting under the original's bitrate.
func TestChooseAfterADirectPlayStall(t *testing.T) {
	b := &fakeBudget{}
	src := h264(domain.AudioStream{Codec: domain.AudioAAC, Channels: 2, Default: true})
	src.BitrateKbps = 5000
	h := withBudget(t, src, b)
	c, err := h.svc.Choose(context.Background(), ChooseRequest{ClientID: "laptop", Link: "x", Profile: chrome(),
		Quality: "auto", OriginalStalled: true, Network: domain.NetworkLAN, AllowDirect: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, c.Decision.Path)
	require.Equal(t, domain.Quality720p, c.Decision.Video.StartTier)
	require.Equal(t, 1, b.holding())
}

// #376 review (the TV's native HLS player): a player that sends no header or cookie names no
// client. Its playlist and segment requests are opened by the session's token alone, checked
// against the session's own viewer: the right token works, a wrong, expired or other session's
// token doesn't, and a request that names a client must still be the session's viewer.
func TestANativePlayerWithoutClientIsOpenedByTheToken(t *testing.T) {
	h := newHarness(t, h264(domain.AudioStream{Codec: domain.AudioEAC3, Channels: 6, Default: true}))
	c, err := choose(t, h, "", domain.NetworkLAN, true)
	require.NoError(t, err)
	id := c.Session.SessionID
	tok := tokenOf(t, c.Session.PlayURL)
	path := func(rest string) string { return HLSPrefix + id + "/" + rest }
	serve := func(client, token, rest string) error {
		_, err := h.svc.Serve(context.Background(), HLSRequest{SessionID: id, ClientID: client, Token: token, Path: path(rest), Rest: rest})
		return err
	}

	require.True(t, h.svc.Authorized(id, "", tok, path("master.m3u8")))
	require.NoError(t, serve("", tok, "master.m3u8"))
	require.NoError(t, serve("", tok, "original/segment-12.ts"))

	other := h.tokens.Sign("another-session", "laptop", HLSPrefix+"another-session/", time.Hour)
	otherViewer := h.tokens.Sign(id, "tv", HLSPrefix+id+"/", time.Hour)
	for name, token := range map[string]string{"wrong": "v1.AAAAAAAAAAA.AAAA", "another session's": other,
		"another viewer's": otherViewer, "none": ""} {
		require.False(t, h.svc.Authorized(id, "", token, path("master.m3u8")), name)
		require.Error(t, serve("", token, "master.m3u8"), name)
	}
	require.False(t, h.svc.Authorized(id, "tv", tok, path("master.m3u8")), "a request naming another client")
	require.Error(t, serve("tv", tok, "master.m3u8"))
	require.False(t, h.svc.Authorized("no-such-session", "", tok, HLSPrefix+"no-such-session/master.m3u8"))

	h.advance(13 * time.Hour)
	require.False(t, h.svc.Authorized(id, "", tok, path("master.m3u8")), "expired")
}
