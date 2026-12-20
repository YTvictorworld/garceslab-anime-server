package handlers

// Characterization test of the stream start through the routes, with what it leaves in "Now
// watching" (the viewer sessions and the relayed playback lane), recorded before refactor step
// S-15 (e) turns the start into the state machine of plan §4.6 bis. Unlike the viewer sessions
// golden, it follows the starts after the route answered: a direct start whose link fails ends its
// session (#256), a relayed start whose link fails or whose built-in player fails late frees the
// lane (#250, #257), a start that gets its link marks its session ready, a cancel frees the slot.
// Regenerate the golden file only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"context"
	"fmt"
	"net/http"
	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/profiles/contracts/sessions"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// recordingPlayer is the server's built-in player ("nativeplayer") of the direct stream manager:
// it keeps the late-failure notifier the start hands it.
type recordingPlayer struct {
	mu       sync.Mutex
	calls    []string
	onFailed func()
}

func (p *recordingPlayer) rec(s string) {
	p.mu.Lock()
	p.calls = append(p.calls, s)
	p.mu.Unlock()
}

func (p *recordingPlayer) BeginOpen(clientId, step string, _ func()) bool {
	p.rec(fmt.Sprintf("BeginOpen client=%s step=%q", clientId, step))
	return true
}
func (p *recordingPlayer) IsOpenActive(string) bool { return true }
func (p *recordingPlayer) UpdateOpenStep(clientId, step string) bool {
	p.rec(fmt.Sprintf("UpdateOpenStep client=%s step=%q", clientId, step))
	return true
}
func (p *recordingPlayer) AbortOpen(clientId string, err error) {
	p.rec(fmt.Sprintf("AbortOpen client=%s err=%v", clientId, err))
}
func (p *recordingPlayer) CloseOpen(clientId string) bool {
	p.rec(fmt.Sprintf("CloseOpen client=%q", clientId))
	return true
}
func (p *recordingPlayer) PlayDebridStream(_ context.Context, _ string, opts debridstream.PlayDebridStreamOptions) error {
	p.rec(fmt.Sprintf("PlayDebridStream client=%s media=%d file=%s", opts.ClientId, opts.MediaId, opts.FileId))
	p.mu.Lock()
	p.onFailed = opts.OnFailed
	p.mu.Unlock()
	return nil
}

func (p *recordingPlayer) played() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.onFailed != nil
}

// after waits for cond and writes the session events sent since the last step.
func (s *sessionsRecorder) after(step string, cond func() bool) {
	t := s.r.env.t
	t.Helper()
	waitUntil(t, step, cond)
	fmt.Fprintf(&s.out, "## %s\n", step)
	evs := s.ws.events()
	for _, e := range evs[s.seen:] {
		if !sessionEventKinds[e.kind] {
			continue
		}
		body := e.body
		if i := strings.Index(body, "SessionID:"); i >= 0 {
			end := strings.IndexAny(body[i:], " }")
			if end > 0 {
				body = body[:i] + "SessionID:<volatile>" + body[i+end:]
			}
		}
		fmt.Fprintf(&s.out, "event to=%s %s %s\n", e.client, e.kind, body)
	}
	s.seen = len(evs)
	s.out.WriteString("\n")
}

func TestCharacterizationPlaybackStartFlow(t *testing.T) {
	player := &recordingPlayer{}
	env, ws, provider := newViewersEnvWith(t, func(*profilesTestEnv) debridstream.DirectStreams { return player })
	tokens := map[string]string{}
	for _, name := range []string{"Ana", "Bob", "Carl", "Dana"} {
		_, tokens[name] = env.session(name, "tv-"+strings.ToLower(name))
	}
	s := &sessionsRecorder{r: &charRecorder{env: env}, ws: ws}
	start := func(step, name string, mediaID int, hash, playbackType string) {
		client := "tv-" + strings.ToLower(name)
		body := map[string]any{
			"mediaId": mediaID, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1", "clientId": client,
			"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
		}
		if playbackType != "" {
			body["playbackType"] = playbackType
		}
		s.do(step, http.MethodPost, "/api/v1/debrid/stream/start", client, tokens[name], body)
	}
	viewers := env.app.ViewerSessions()
	sessionOf := func(client string) bool { _, ok := viewers.Get(client); return ok }
	laneBusy := func() bool { _, busy := env.app.ProfilesRuntime.Lane.ActiveOwner(); return busy }

	start("Ana starts a direct stream", "Ana", 1, "a1", "externalPlayerLink")
	s.viewers(tokens["Ana"])
	provider.fail("item-a1")
	close(provider.gate("item-a1"))
	// The registry removes the session, then sends viewer-session-ended outside its lock (#326):
	// wait for both, or the event can land in the next step.
	s.after("Ana's link fails: her session ends", func() bool {
		return !sessionOf("tv-ana") && ws.has("tv-ana", sessions.EventSessionEnded, "Reason:failed MediaID:1")
	})
	s.viewers(tokens["Ana"])

	start("Bob starts a stream through the server", "Bob", 2, "b2", "")
	s.viewers(tokens["Ana"])
	provider.fail("item-b2")
	close(provider.gate("item-b2"))
	s.after("Bob's link fails: the lane is freed", func() bool { return !laneBusy() })
	s.viewers(tokens["Ana"])

	start("Carl starts the server's built-in player", "Carl", 3, "c3", "nativeplayer")
	close(provider.gate("item-c3"))
	s.after("Carl's player gets the link", player.played)
	s.viewers(tokens["Ana"])
	player.mu.Lock()
	onFailed := player.onFailed
	player.mu.Unlock()
	onFailed()
	s.after("Carl's player can't load the file: the lane is freed", func() bool { return !laneBusy() })
	s.viewers(tokens["Ana"])

	start("Dana starts a direct stream", "Dana", 4, "d4", "externalPlayerLink")
	close(provider.gate("item-d4"))
	s.after("Dana's link comes: her session is ready", func() bool {
		v, ok := viewers.Get("tv-dana")
		return ok && v.State == "ready"
	})
	s.viewers(tokens["Ana"])
	s.do("Dana cancels her stream", http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-dana", tokens["Dana"], map[string]any{"options": map[string]any{"removeTorrent": false}})
	s.viewers(tokens["Ana"])

	start("Ana starts again and leaves while it prepares", "Ana", 1, "a5", "externalPlayerLink")
	s.do("Ana cancels", http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-ana", tokens["Ana"], map[string]any{"options": map[string]any{"removeTorrent": true}})
	s.viewers(tokens["Ana"])

	s.out.WriteString("## player calls\n")
	player.mu.Lock()
	for _, c := range player.calls {
		s.out.WriteString(c + "\n")
	}
	player.mu.Unlock()
	require.False(t, laneBusy())

	s.r.out = s.out
	s.r.check(t, "playback_start_flow_characterization.golden")
}
