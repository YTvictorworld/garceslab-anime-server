package playbacksession

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/domain"
)

const (
	// IdleLifetime ends a session nobody asked anything of for this long (plan §3.5 point 6). A
	// paused player keeps it with GET /api/v1/playback/sessions/{id}.
	IdleLifetime = 60 * time.Second
	// TokenLifetime is how long a session's links are valid (playtoken caps it at 12 h too).
	TokenLifetime = 12 * time.Hour
	// HLSPrefix is where a session's playlists and segments are: HLSPrefix + id + "/".
	HLSPrefix = "/api/v1/playback/hls/"
	// janitorEvery is how often idle sessions are looked for.
	janitorEvery = 10 * time.Second
)

// Options are the service's ports.
type Options struct {
	Sources    Sources
	Transcoder Transcoder
	Subtitles  Subtitles
	Tokens     Tokens
	Logger     Logger
	// Budget says whether a conversion may start (nil: video conversion is unavailable).
	Budget ConversionBudget
	// Now is the clock (nil: time.Now).
	Now func() time.Time
}

// Service keeps the playback sessions.
type Service struct {
	opts Options

	mu       sync.Mutex
	sessions map[string]*session
	closed   bool
	stop     chan struct{}
	done     chan struct{}
}

type session struct {
	id              string
	clientID        string
	viewerSessionID string
	network         domain.Network
	profile         domain.ClientProfile
	request         domain.Request
	file            domain.OCRFile
	source          Source
	desc            domain.Source
	decision        domain.Decision
	notice          string
	key             string // the converter's session key (changes when the session is reopened)
	rev             int
	subtitles       SubtitleChannel
	generations     *atomic.Int64
	lastUsed        time.Time
	// release frees the session's conversion slot (nil: it holds none).
	release func()
	// patchMu runs the session's patches one after the other (held for a whole Patch; never
	// taken under Service.mu).
	patchMu sync.Mutex
}

// New makes the service and starts its idle check (Close stops it).
func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	s := &Service{opts: opts, sessions: map[string]*session{}, stop: make(chan struct{}), done: make(chan struct{})}
	go s.janitor()
	return s
}

// ChooseRequest is a browser's start once its debrid link is ready.
type ChooseRequest struct {
	ClientID        string
	ViewerSessionID string
	Link            string
	Profile         domain.ClientProfile
	// Quality is what the client asked for ("": the network's default).
	Quality string
	// QualityByNetwork is the person's pick per place ("home", "away"), used when Quality is "".
	QualityByNetwork map[string]string
	// OriginalStalled: the original stalled in this browser (its direct play, or Auto's copied
	// original before a restart): Auto converts, starting under the original's bitrate.
	OriginalStalled bool
	Network         domain.Network
	AudioTrack      int64
	SubtitleTrack   int64
	// AllowDirect is false when the device can't play the file directly right now (the server's
	// direct stream relay serves another device): the session then repackages it.
	AllowDirect bool
	// OnQueue hears how many starts are ahead while this one waits for a conversion slot (nil:
	// nobody).
	OnQueue func(ahead int)
	// File is the release's file (provider, info hash, file id): its OCR tracks (#100 §5) are
	// listed with the session's tracks.
	File domain.OCRFile
}

// Choice is how the stream plays: directly (Session nil) or through a session.
type Choice struct {
	Decision domain.Decision
	Notice   string
	// Metadata is the file's parsed header (the player's track menus).
	Metadata *matroska.Metadata
	Session  *View
}

// View is what a client sees of its session.
type View struct {
	SessionID string
	Decision  domain.Decision
	Notice    string
	PlayURL   string
	Network   domain.Network
	Source    domain.Source
	// File is the release's file (its OCR tracks).
	File domain.OCRFile
}

// Choose decides how the stream plays on the device and opens a session when it needs one.
func (s *Service) Choose(ctx context.Context, req ChooseRequest) (Choice, error) {
	if req.ClientID == "" {
		return Choice{}, badRequest("This device has no client id; reload the page.", errors.New("no client id"))
	}
	asked := domain.PickQuality(req.Quality, req.QualityByNetwork, req.Network)
	quality, ok := domain.ParseQuality(asked, req.Network)
	if !ok {
		return Choice{}, badRequest(fmt.Sprintf("Unknown quality %q.", asked), domain.ErrUnknownQuality)
	}
	profile, err := domain.ResolveClientProfile(req.Profile)
	if err != nil {
		return Choice{}, badRequest("This device's capabilities couldn't be read; reload the page.", err)
	}
	id, err := newID()
	if err != nil {
		return Choice{}, err
	}
	src, err := s.opts.Sources.Open(ctx, id, req.Link)
	if err != nil {
		return Choice{}, sourceError(err)
	}
	desc := src.Description()
	request := domain.Request{Quality: quality, AudioTrack: req.AudioTrack, SubtitleTrack: req.SubtitleTrack, OriginalStalled: req.OriginalStalled}
	d, notice, release, err := s.decide(ctx, id, desc, profile, request, req.AllowDirect, true, req.OnQueue)
	if err != nil {
		src.Close()
		return Choice{}, err
	}
	// release stays nil when no slot was taken: sess.release is the session's slot or nil, never a
	// stand-in, or Patch would take a nil-looking session for one holding a slot and drop the slot
	// a later conversion takes (it stayed held until a restart).
	freeSlot := func() {
		if release != nil {
			release()
		}
	}
	s.log(id, req.ClientID, profile, req.Network, desc, d, notice)
	if d.Path == domain.PathDirect {
		freeSlot()
		metadata := src.Metadata()
		src.Close()
		return Choice{Decision: d, Notice: notice, Metadata: metadata}, nil
	}

	sess := &session{
		id: id, clientID: req.ClientID, viewerSessionID: req.ViewerSessionID, network: req.Network,
		profile: profile, request: request, file: req.File, source: src, desc: desc, decision: d, notice: notice,
		generations: new(atomic.Int64), lastUsed: s.opts.Now(), release: release,
	}
	sess.key = sessionKey(id, 0)
	if err := s.opts.Transcoder.Open(sess.key, src.Input(), desc, d); err != nil {
		freeSlot()
		src.Close()
		return Choice{}, conversionUnavailable(firstReason(d))
	}
	// The session is complete (its side channel too) before anyone else can see it: an end that
	// comes right after it is published (its viewer's session ended) closes everything it has.
	sess.subtitles = s.opts.Subtitles.Start(req.ClientID, id, src, sess.generations)
	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		// The server stops, or the start was cancelled (its viewer session ended) meanwhile.
		s.mu.Unlock()
		sess.subtitles.Close()
		s.opts.Transcoder.Close(sess.key)
		freeSlot()
		src.Close()
		return Choice{}, sessionEnded()
	}
	s.sessions[id] = sess
	s.mu.Unlock()
	sess.subtitles.Seek(0)
	s.mu.Lock()
	if s.sessions[id] != sess {
		// Ended right after it was published: don't hand the player a link that no longer works.
		s.mu.Unlock()
		return Choice{}, sessionEnded()
	}
	view := s.viewLocked(sess)
	s.mu.Unlock()
	return Choice{Decision: d, Notice: notice, Metadata: src.Metadata(), Session: &view}, nil
}

// decide runs the ladder. A converted path (plan §4.4) needs a conversion slot of the budget:
// when it can't have one, the original plays with a notice if the device plays it without a
// conversion; otherwise the start waits in the budget's queue (wait) or gets a plain error
// (TRANSCODE_BUSY, SERVER_TOO_HOT, CONVERSION_UNAVAILABLE). release frees the slot it took (nil:
// none taken).
func (s *Service) decide(ctx context.Context, id string, desc domain.Source, p domain.ClientProfile, req domain.Request, allowDirect, wait bool, onQueue func(int)) (domain.Decision, string, func(), error) {
	ladder := domain.DefaultLadder()
	if !allowDirect {
		ladder = domain.CopyLadder()
	}
	d, err := ladder.Decide(desc, p, req)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrUnknownAudioTrack), errors.Is(err, domain.ErrUnknownSubtitleTrack), errors.Is(err, domain.ErrUnknownQuality):
			return domain.Decision{}, "", nil, badRequest("That track or quality isn't in this file.", err)
		default:
			return domain.Decision{}, "", nil, conversionUnavailable(err.Error())
		}
	}
	if !d.Path.NeedsConversion() {
		return d, "", nil, nil
	}
	orig, origErr := domain.Decision{}, errors.New("not tried")
	if req.Quality != domain.QualityOriginal {
		o := req
		o.Quality = domain.QualityOriginal
		orig, origErr = ladder.Decide(desc, p, o)
	}
	origOK := origErr == nil && !orig.Path.NeedsConversion()
	if s.opts.Budget == nil {
		if origOK {
			return orig, noticeUnavailable, nil, nil
		}
		return domain.Decision{}, "", nil, conversionUnavailable(firstReason(d))
	}
	release, err := s.opts.Budget.Acquire(ctx, id, wait && !origOK, onQueue)
	if err == nil {
		return d, "", release, nil
	}
	if ctx.Err() != nil {
		return domain.Decision{}, "", nil, ctx.Err()
	}
	switch {
	case errors.Is(err, ErrConversionHot):
		if origOK {
			return orig, noticeHot, nil, nil
		}
		return domain.Decision{}, "", nil, serverTooHot(err)
	case errors.Is(err, ErrConversionUnavailable):
		if origOK {
			return orig, noticeUnavailable, nil, nil
		}
		return domain.Decision{}, "", nil, conversionUnavailable(firstReason(d))
	default:
		if origOK {
			return orig, noticeBusy, nil, nil
		}
		return domain.Decision{}, "", nil, transcodeBusy(err)
	}
}

// samePlan reports whether two decisions make the same stream: everything but the quality's name
// and the reasons.
func samePlan(a, b domain.Decision) bool {
	a.Quality, b.Quality = "", ""
	a.Reasons, b.Reasons = nil, nil
	return reflect.DeepEqual(a, b)
}

func firstReason(d domain.Decision) string {
	if len(d.Reasons) > 0 {
		return strings.TrimSuffix(d.Reasons[0], ".")
	}
	return "its format"
}

// PatchRequest changes a session's audio track or quality.
type PatchRequest struct {
	AudioTrack *int64
	Quality    *string
	// OriginalStalled says Auto's original stalled on the device: Auto converts from then on in
	// this session (it is kept with the session's request; false changes nothing).
	OriginalStalled bool
}

// Patch decides again for the same file and device: the session is reopened on the converter
// under a new key when the plan changes (a new playUrl). It stays a repackaged session. Patches of
// one session run one after the other: each reads the request the previous one installed, and
// closes exactly the key it replaces.
func (s *Service) Patch(ctx context.Context, id, clientID string, p PatchRequest) (View, error) {
	sess, err := s.own(id, clientID)
	if err != nil {
		return View{}, err
	}
	sess.patchMu.Lock()
	defer sess.patchMu.Unlock()

	s.mu.Lock()
	if s.sessions[id] != sess {
		s.mu.Unlock()
		return View{}, sessionEnded()
	}
	req, network, profile, desc, input := sess.request, sess.network, sess.profile, sess.desc, sess.source.Input()
	oldKey := sess.key
	newKey := sessionKey(id, sess.rev+1)
	s.mu.Unlock()

	if p.AudioTrack != nil {
		req.AudioTrack = *p.AudioTrack
	}
	if p.Quality != nil {
		q, ok := domain.ParseQuality(*p.Quality, network)
		if !ok {
			return View{}, badRequest(fmt.Sprintf("Unknown quality %q.", *p.Quality), domain.ErrUnknownQuality)
		}
		req.Quality = q
	}
	if p.OriginalStalled {
		req.OriginalStalled = true
	}
	d, notice, release, err := s.decide(ctx, id, desc, profile, req, false, false, nil)
	if err != nil {
		return View{}, err
	}
	s.log(id, clientID, profile, network, desc, d, notice)

	// The same plan as the session's: nothing to reopen (the player keeps its link and doesn't
	// reload; Auto asking again while no slot is free gets the same step-down; Auto and Original
	// both playing the original copied are the same stream). Only the labels change: the
	// quality, the reasons, the notice.
	s.mu.Lock()
	if s.sessions[id] == sess && samePlan(sess.decision, d) {
		sess.request, sess.decision, sess.notice = req, d, notice
		sess.lastUsed = s.opts.Now()
		if release != nil {
			// The session's slot (the budget hands the same one to the same session): kept.
			sess.release = release
		}
		view := s.viewLocked(sess)
		s.mu.Unlock()
		return view, nil
	}
	s.mu.Unlock()

	if err := s.opts.Transcoder.Open(newKey, input, desc, d); err != nil {
		s.mu.Lock()
		newSlot := release != nil && sess.release == nil
		s.mu.Unlock()
		if newSlot {
			release() // taken for this plan, which can't open
		}
		return View{}, conversionUnavailable(firstReason(d))
	}
	s.mu.Lock()
	if s.sessions[id] != sess {
		// Ended meanwhile: end() closed the key it saw (the old one) and freed the slot it held;
		// the new key is this Patch's to close.
		s.mu.Unlock()
		s.opts.Transcoder.Close(newKey)
		if release != nil {
			release() // the session's slot, already freed by end(), or one taken for this plan
		}
		return View{}, sessionEnded()
	}
	sess.rev++
	sess.key, sess.request, sess.decision, sess.notice = newKey, req, d, notice
	sess.lastUsed = s.opts.Now()
	// One conversion slot per session: a converted plan keeps the one it holds (the budget
	// returns the same slot), a plan without conversion frees it.
	var free func()
	switch {
	case d.Path.NeedsConversion() && release != nil:
		sess.release = release
	case !d.Path.NeedsConversion() && sess.release != nil:
		free, sess.release = sess.release, nil
	}
	view := s.viewLocked(sess)
	s.mu.Unlock()
	s.opts.Transcoder.Close(oldKey)
	if free != nil {
		free()
	}
	return view, nil
}

// Get returns the client's session (a fresh link), and keeps it alive.
func (s *Service) Get(id, clientID string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil || sess.clientID != clientID {
		return View{}, sessionEnded()
	}
	sess.lastUsed = s.opts.Now()
	return s.viewLocked(sess), nil
}

// Delete ends the client's session (the player closed).
func (s *Service) Delete(id, clientID string) error {
	sess, err := s.own(id, clientID)
	if err != nil {
		return err
	}
	s.end(sess)
	return nil
}

// EndForClient ends every session of the client (its viewer session ended, or it started
// something else).
func (s *Service) EndForClient(clientID string) {
	s.mu.Lock()
	var ended []*session
	for _, sess := range s.sessions {
		if sess.clientID == clientID {
			ended = append(ended, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range ended {
		s.end(sess)
	}
}

// Seek tells the side channel of the client's session where its player is now.
func (s *Service) Seek(clientID, sessionID string, seconds float64) {
	s.mu.Lock()
	sess := s.sessions[sessionID]
	if sess == nil || sess.clientID != clientID {
		s.mu.Unlock()
		return
	}
	sess.lastUsed = s.opts.Now()
	ch := sess.subtitles
	s.mu.Unlock()
	if ch != nil {
		ch.Seek(seconds)
	}
}

// Has reports whether the client has the session (the player events' routing).
func (s *Service) Has(clientID, sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[sessionID]
	return sess != nil && sess.clientID == clientID
}

// Authorized reports whether a request for path carries a token of a live session of clientID:
// the server's password check lets such a request through (a player's segment request carries no
// API header), and the route then checks it again.
//
// clientID "" (the request named no client: a native HLS player sends no header or cookie) stands
// for the session's own viewer: the token is still checked against it, so it opens only this
// session's paths, for its viewer, until it expires. A request that names a client must be that
// viewer.
func (s *Service) Authorized(sessionID, clientID, token, path string) bool {
	clientID = s.viewerOr(sessionID, clientID)
	if s.opts.Tokens.Verify(token, sessionID, clientID, HLSPrefix+sessionID+"/", path) != nil {
		return false
	}
	return s.Has(clientID, sessionID)
}

// viewerOr is clientID, or the session's own viewer when clientID is "" ("" if no such session).
func (s *Service) viewerOr(sessionID, clientID string) string {
	if clientID != "" {
		return clientID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[sessionID]; sess != nil {
		return sess.clientID
	}
	return ""
}

// HLSRequest is a request for a session's playlist or segment.
type HLSRequest struct {
	SessionID string
	ClientID  string
	Token     string
	// Path is the request's whole URL path; Rest is what follows HLSPrefix + id + "/".
	Path string
	Rest string
}

// HLSAnswer is a playlist (Playlist set) or a segment file (File set).
type HLSAnswer struct {
	Playlist string
	File     string
}

// Serve answers a playlist or segment request of the session the token was signed for, for the
// client that opened it. Nothing from the path reaches the filesystem: qualities and audio
// tracks are checked against the session's own lists, segment names against segment-N.ts.
func (s *Service) Serve(ctx context.Context, r HLSRequest) (HLSAnswer, error) {
	r.ClientID = s.viewerOr(r.SessionID, r.ClientID) // see Authorized
	prefix := HLSPrefix + r.SessionID + "/"
	if err := s.opts.Tokens.Verify(r.Token, r.SessionID, r.ClientID, prefix, r.Path); err != nil {
		return HLSAnswer{}, sessionEnded()
	}
	s.mu.Lock()
	sess := s.sessions[r.SessionID]
	if sess == nil || sess.clientID != r.ClientID {
		s.mu.Unlock()
		return HLSAnswer{}, sessionEnded()
	}
	sess.lastUsed = s.opts.Now()
	key := sess.key
	src := sess.source
	s.mu.Unlock()

	answer, err := s.serve(ctx, key, r.Token, r.Rest)
	if err == nil || errors.Is(err, ErrNotFound) {
		return answer, err
	}
	if f := src.Failure(); f != nil {
		return HLSAnswer{}, sourceError(f)
	}
	if errors.Is(err, ErrSessionEnded) {
		s.mu.Lock()
		alive := s.sessions[r.SessionID] == sess
		changed := alive && sess.key != key
		s.mu.Unlock()
		if changed {
			// A patch reopened the session under a new key while this request was on its way.
			return HLSAnswer{}, playbackChanged(err)
		}
		if !alive {
			return HLSAnswer{}, sessionEnded()
		}
	}
	if ctx.Err() != nil {
		return HLSAnswer{}, ctx.Err()
	}
	return HLSAnswer{}, segmentFailed(err)
}

func (s *Service) serve(ctx context.Context, key, token, rest string) (HLSAnswer, error) {
	t := s.opts.Transcoder
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 1 && parts[0] == "master.m3u8":
		pl, err := t.Master(ctx, key, token)
		return HLSAnswer{Playlist: pl}, err
	case len(parts) == 3 && parts[0] == "audio":
		n, err := strconv.ParseInt(parts[1], 10, 32)
		if err != nil || !slices.Contains(t.AudioIndexes(key), int32(n)) {
			return HLSAnswer{}, ErrNotFound
		}
		if parts[2] == "index.m3u8" {
			pl, err := t.AudioIndex(ctx, key, int32(n), token)
			return HLSAnswer{Playlist: pl}, err
		}
		seg, ok := segmentNumber(parts[2])
		if !ok {
			return HLSAnswer{}, ErrNotFound
		}
		f, err := t.AudioSegment(ctx, key, int32(n), seg)
		return HLSAnswer{File: f}, err
	case len(parts) == 2:
		if !slices.Contains(t.Qualities(key), parts[0]) {
			return HLSAnswer{}, ErrNotFound
		}
		if parts[1] == "index.m3u8" {
			pl, err := t.VideoIndex(ctx, key, parts[0], token)
			return HLSAnswer{Playlist: pl}, err
		}
		seg, ok := segmentNumber(parts[1])
		if !ok {
			return HLSAnswer{}, ErrNotFound
		}
		f, err := t.VideoSegment(ctx, key, parts[0], seg)
		return HLSAnswer{File: f}, err
	}
	return HLSAnswer{}, ErrNotFound
}

// segmentNumber reads a segment name: segment-N.ts, N one to six digits.
func segmentNumber(name string) (int32, bool) {
	digits, ok := strings.CutPrefix(name, "segment-")
	if !ok {
		return 0, false
	}
	digits, ok = strings.CutSuffix(digits, ".ts")
	if !ok || len(digits) == 0 || len(digits) > 6 {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(digits, 10, 32)
	return int32(n), err == nil
}

// Close ends every session and stops the idle check.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	all := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		all = append(all, sess)
	}
	s.mu.Unlock()
	close(s.stop)
	<-s.done
	for _, sess := range all {
		s.end(sess)
	}
}

func (s *Service) janitor() {
	defer close(s.done)
	t := time.NewTicker(janitorEvery)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.EndIdle()
		}
	}
}

// EndIdle ends the sessions nobody asked anything of for IdleLifetime.
func (s *Service) EndIdle() {
	now := s.opts.Now()
	s.mu.Lock()
	var idle []*session
	for _, sess := range s.sessions {
		if now.Sub(sess.lastUsed) >= IdleLifetime {
			idle = append(idle, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range idle {
		s.end(sess)
	}
}

// end forgets the session, then stops its subtitles, its converter session and its source (the
// converter first: its key is refused from then on, so a late request can't start it again on
// a source that is gone).
func (s *Service) end(sess *session) {
	s.mu.Lock()
	if s.sessions[sess.id] != sess {
		s.mu.Unlock()
		return
	}
	delete(s.sessions, sess.id)
	key := sess.key
	release := sess.release
	sess.release = nil
	s.mu.Unlock()
	if sess.subtitles != nil {
		sess.subtitles.Close()
	}
	s.opts.Transcoder.Close(key)
	if release != nil {
		release() // after its ffmpeg was told to stop
	}
	sess.source.Close()
}

func (s *Service) own(id, clientID string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil || sess.clientID != clientID {
		return nil, sessionEnded()
	}
	sess.lastUsed = s.opts.Now()
	return sess, nil
}

func (s *Service) viewLocked(sess *session) View {
	prefix := HLSPrefix + sess.id + "/"
	token := s.opts.Tokens.Sign(sess.id, sess.clientID, prefix, TokenLifetime)
	return View{
		SessionID: sess.id,
		Decision:  sess.decision,
		Notice:    sess.notice,
		PlayURL:   fmt.Sprintf("%smaster.m3u8?token=%s&r=%d", prefix, token, sess.rev),
		Network:   sess.network,
		Source:    sess.desc,
		File:      sess.file,
	}
}

func (s *Service) log(id, clientID string, p domain.ClientProfile, n domain.Network, desc domain.Source, d domain.Decision, notice string) {
	if s.opts.Logger == nil {
		return
	}
	s.opts.Logger.Decision(DecisionLog{
		SessionID: id, ClientID: clientID, Path: d.Path, Quality: d.Quality, Preset: p.Preset,
		Network: n, Source: Summary(desc), Reasons: d.Reasons, Notice: notice,
	})
}

// Summary is a short description of a file for the logs (never its name or link).
func Summary(src domain.Source) string {
	var b strings.Builder
	b.WriteString(string(src.Container))
	if v := src.Video; v != nil {
		fmt.Fprintf(&b, " %s", v.Codec)
		if v.Profile != "" {
			fmt.Fprintf(&b, " %s", v.Profile)
		}
		if v.BitDepth > 0 {
			fmt.Fprintf(&b, " %d-bit", v.BitDepth)
		}
		fmt.Fprintf(&b, " %dx%d", v.Width, v.Height)
	}
	for _, a := range src.Audio {
		fmt.Fprintf(&b, ", %s %dch", a.Codec, a.Channels)
	}
	if n := len(src.Subtitles); n > 0 {
		fmt.Fprintf(&b, ", %d subtitle tracks", n)
	}
	if src.BitrateKbps > 0 {
		fmt.Fprintf(&b, ", %d kbps", src.BitrateKbps)
	}
	if !src.Seek.VideoKeyframes {
		b.WriteString(", no usable seek index")
	}
	return b.String()
}

// sessionKey is the converter's key of a session's revision rev (a letters, digits and "-" name:
// it names the converter's folder).
func sessionKey(id string, rev int) string {
	return fmt.Sprintf("%s-%d", id, rev)
}

// newID is a 128-bit random session id.
func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// OCRSource is what the OCR of a session's image track needs (#100 §5, the subtitle menu's "ask
// for OCR now"): the file's identity, a reader of the file (through the session's source), the
// image track (checked against the session's own list) and where the viewer is in it.
func (s *Service) OCRSource(id, clientID string, track int64) (domain.OCRFile, func() (io.ReadSeekCloser, error), domain.SubtitleStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil || sess.clientID != clientID {
		return domain.OCRFile{}, nil, domain.SubtitleStream{}, sessionEnded()
	}
	sub, ok := sess.desc.SubtitleTrack(track)
	if !ok || sub.Kind != domain.SubtitleImage {
		return domain.OCRFile{}, nil, domain.SubtitleStream{}, ErrNotFound
	}
	if !sess.file.Valid() {
		return domain.OCRFile{}, nil, domain.SubtitleStream{}, ErrNotFound
	}
	sess.lastUsed = s.opts.Now()
	return sess.file, sess.source.OpenReader, sub, nil
}

// SessionFile returns the client's session's file (its OCR tracks).
func (s *Service) SessionFile(id, clientID string) (domain.OCRFile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil || sess.clientID != clientID {
		return domain.OCRFile{}, false
	}
	return sess.file, sess.file.Valid()
}
