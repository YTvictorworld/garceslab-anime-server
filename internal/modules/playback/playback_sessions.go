package playback

import (
	"context"
	"strings"
	"sync"

	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/loopback"
	"seanime/internal/modules/playback/infrastructure/playbacksessions"
	"seanime/internal/modules/playback/infrastructure/playtoken"
	"seanime/internal/player"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// The browsers' playback sessions (#100, step 10): the use case with its adapters, the loopback
// source (made on first use), its own converter, the side channel sending to the native player,
// and the player's events: a seek moves the side channel, the player's end ends the session.

type playbackSessions struct {
	svc *playbacksession.Service

	lbMu sync.Mutex
	lb   *loopback.Server

	sub  player.Subscriber
	done chan struct{}
}

func newPlaybackSessions(m *Module, deps Deps) (*playbackSessions, error) {
	tokens, err := playtoken.New()
	if err != nil {
		return nil, err
	}
	ps := &playbackSessions{}
	logger := deps.Logger
	if logger == nil {
		logger = new(zerolog.Nop())
	}
	ps.svc = playbacksession.New(playbacksession.Options{
		Sources:    &playbacksessions.Sources{Loopback: ps.loopback(logger), Logger: logger},
		Transcoder: &playbacksessions.Transcoder{Cassette: m.transcoder.PlaybackCassette},
		Subtitles:  &playbacksessions.Subtitles{Sink: m.nativePlayer, Logger: logger},
		Tokens:     tokens,
		Logger:     &playbacksessions.Logger{Log: logger},
	})
	ps.sub = m.coordinator.Subscribe("playbacksessions")
	ps.done = make(chan struct{})
	go ps.listen()
	return ps, nil
}

func (ps *playbackSessions) loopback(logger *zerolog.Logger) func() (*loopback.Server, error) {
	return func() (*loopback.Server, error) {
		ps.lbMu.Lock()
		defer ps.lbMu.Unlock()
		if ps.lb != nil {
			return ps.lb, nil
		}
		lb, err := loopback.New(logger)
		if err != nil {
			return nil, err
		}
		ps.lb = lb
		return lb, nil
	}
}

// listen routes the player's events of a playback session: its seeks to the side channel, its
// end to the session's end.
func (ps *playbackSessions) listen() {
	defer close(ps.done)
	for ev := range ps.sub.Events() {
		func() {
			defer util.RecoverInModule("playbacksessions/listen")
			key := ev.GetSessionKey()
			if key.PlaybackID == "" || !ps.svc.Has(key.ClientID, key.PlaybackID) {
				return
			}
			switch e := ev.(type) {
			case *player.SeekedEvent:
				ps.svc.Seek(key.ClientID, key.PlaybackID, e.CurrentTime)
			case *player.TerminatedEvent:
				_ = ps.svc.Delete(key.PlaybackID, key.ClientID)
			}
		}()
	}
}

func (ps *playbackSessions) close(coordinator interface{ Unsubscribe(string) }) {
	ps.svc.Close()
	if coordinator != nil {
		coordinator.Unsubscribe("playbacksessions")
		<-ps.done
	}
	ps.lbMu.Lock()
	lb := ps.lb
	ps.lb = nil
	ps.lbMu.Unlock()
	if lb != nil {
		_ = lb.Close()
	}
}

// browserSessions adapts the use case to the stream start's port.
type browserSessions struct{ svc *playbacksession.Service }

func (b browserSessions) Choose(ctx context.Context, c debridstream.BrowserChoice) (debridstream.BrowserChosen, error) {
	choice, err := b.svc.Choose(ctx, playbacksession.ChooseRequest{
		ClientID: c.ClientID, ViewerSessionID: c.ViewerSessionID, Link: c.Link, Profile: c.Profile,
		Quality: c.Quality, Network: domain.ParseNetwork(c.Network), AllowDirect: c.AllowDirect,
	})
	if err != nil {
		return debridstream.BrowserChosen{}, err
	}
	out := debridstream.BrowserChosen{Direct: choice.Session == nil, Metadata: choice.Metadata}
	if len(choice.Decision.Reasons) > 0 {
		out.Reason = choice.Decision.Reasons[0]
	}
	if choice.Session != nil {
		out.SessionID, out.PlayURL = choice.Session.SessionID, choice.Session.PlayURL
	}
	return out, nil
}

func (b browserSessions) End(sessionID, clientID string) { _ = b.svc.Delete(sessionID, clientID) }

// PlaybackLinkAllowed reports whether a request is a playback session's playlist or segment with
// its valid token, for its viewer: the server's password check lets it through (a video element
// sends no API header). Anything else gets the password check as usual.
func (m *Module) PlaybackLinkAllowed(c echo.Context) bool {
	if m.playback == nil || c == nil || m.clientID == nil {
		return false
	}
	path := c.Request().URL.Path
	rest, ok := strings.CutPrefix(path, playbacksession.HLSPrefix)
	if !ok {
		return false
	}
	id, _, ok := strings.Cut(rest, "/")
	if !ok || id == "" {
		return false
	}
	return m.playback.svc.Authorized(id, m.clientID(c), c.QueryParam("token"), path)
}
