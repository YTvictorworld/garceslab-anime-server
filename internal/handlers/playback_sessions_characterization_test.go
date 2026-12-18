package handlers

// Characterization test of the viewer-session side of playback (refactor step S-15 (b)–(d), PR 3b
// of the grouped refactor): what the debrid stream start, the stream cancel, the per-device manual
// tracking and sync-current-progress answer, which viewer sessions they leave behind ("Now
// watching") and which session events each device hears. It locks the TV's flows before the
// debrid stream start, the manual tracking routes and the player glue move to the playback module.
// The stream events themselves are locked by the debrid stream start golden. Regenerate the golden
// file only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"seanime/internal/modules/profiles/contracts/sessions"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// sessionEventKinds are the events of the viewer sessions (sent by the registry, synchronously
// inside the request that caused them).
var sessionEventKinds = map[string]bool{
	sessions.EventSessionEnded:          true,
	sessions.EventManualTrackingState:   true,
	sessions.EventManualTrackingStopped: true,
}

// sessionsVolatileKeys are random ids and times in the answers and events.
var sessionsVolatileKeys = map[string]bool{"id": true, "sessionId": true, "startedAt": true, "lastSeen": true}

func normalizeSessionsVolatile(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if sessionsVolatileKeys[k] {
				if s, ok := val.(string); ok && s != "" {
					t[k] = "<volatile>"
				}
				continue
			}
			t[k] = normalizeSessionsVolatile(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = normalizeSessionsVolatile(t[i])
		}
		return t
	}
	return v
}

type sessionsRecorder struct {
	r    *charRecorder
	ws   *viewerWS
	seen int
	out  bytes.Buffer
}

// do sends the request and writes its answer and the session events it caused, in order.
func (s *sessionsRecorder) do(step, method, path, client, token string, body any) int {
	t := s.r.env.t
	t.Helper()
	code, raw := s.r.raw(method, path, client, token, body)
	fmt.Fprintf(&s.out, "## %s\n%s %s (client %q) -> %d %s\n", step, method, path, client, code, http.StatusText(code))
	s.writeJSON(raw)
	evs := s.ws.events()
	for _, e := range evs[s.seen:] {
		if !sessionEventKinds[e.kind] {
			continue
		}
		body := e.body
		// Payloads are written with %+v; hide the session id (random) inside them.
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
	return code
}

// viewers writes "Now watching" (sorted by profile, ids hidden).
func (s *sessionsRecorder) viewers(token string) {
	t := s.r.env.t
	t.Helper()
	code, raw := s.r.raw(http.MethodGet, "/api/v1/profiles/viewers", "tv-ana", token, nil)
	require.Equal(t, http.StatusOK, code, string(raw))
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	if data, ok := decoded["data"].(map[string]any); ok {
		if list, ok := data["sessions"].([]any); ok {
			sort.Slice(list, func(i, j int) bool {
				return fmt.Sprint(list[i].(map[string]any)["profileName"]) < fmt.Sprint(list[j].(map[string]any)["profileName"])
			})
		}
	}
	b, err := json.Marshal(decoded)
	require.NoError(t, err)
	s.out.WriteString("viewers: ")
	s.writeJSON(b)
	s.out.WriteString("\n")
}

func (s *sessionsRecorder) writeJSON(raw []byte) {
	t := s.r.env.t
	if len(bytes.TrimSpace(raw)) == 0 {
		s.out.WriteString("(empty)\n")
		return
	}
	var v any
	require.NoError(t, json.Unmarshal(raw, &v), string(raw))
	norm, err := json.Marshal(normalizeSessionsVolatile(v))
	require.NoError(t, err)
	s.out.Write(norm)
	s.out.WriteString("\n")
}

func TestCharacterizationPlaybackViewerSessions(t *testing.T) {
	env, ws, _ := newViewersEnv(t)
	tokens := map[string]string{}
	for _, name := range []string{"Ana", "Bob", "Carl", "Dana"} {
		_, tokens[name] = env.session(name, "tv-"+strings.ToLower(name))
	}
	s := &sessionsRecorder{r: &charRecorder{env: env}, ws: ws}
	start := func(step, name string, mediaID int, playbackType string) {
		client := "tv-" + strings.ToLower(name)
		hash := fmt.Sprintf("hash%d", mediaID)
		s.do(step, http.MethodPost, "/api/v1/debrid/stream/start", client, tokens[name], map[string]any{
			"mediaId": mediaID, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
			"playbackType": playbackType, "clientId": client,
			"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
		})
	}
	tracking := func(step, name, action string, body map[string]any) {
		s.do(step, http.MethodPost, "/api/v1/playback-manager/manual-tracking/"+action, "tv-"+strings.ToLower(name), tokens[name], body)
	}

	start("the parked desktop player is refused", "Ana", 1, "default")
	start("Ana starts a direct stream", "Ana", 1, "externalPlayerLink")
	s.viewers(tokens["Ana"])
	tracking("Ana's player starts tracking", "Ana", "start", map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	s.viewers(tokens["Ana"])
	start("Bob starts a direct stream", "Bob", 2, "externalPlayerLink")
	start("Carl starts a stream without a player", "Carl", 3, "none")
	start("Dana doesn't fit", "Dana", 4, "externalPlayerLink")
	tracking("Dana's tracking doesn't fit either", "Dana", "start", map[string]any{"mediaId": 4, "episodeNumber": 1, "clientId": "tv-dana"})
	start("Ana's TV retries the link", "Ana", 1, "externalPlayerLink")
	s.viewers(tokens["Ana"])
	tracking("a cancel without episode keeps a session still being prepared", "Bob", "cancel", map[string]any{})
	tracking("Bob cancels the tracking of his episode", "Bob", "cancel", map[string]any{"mediaId": 2, "episodeNumber": 1})
	s.do("Ana saves her progress", http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "tv-ana", tokens["Ana"], map[string]any{})
	s.do("nothing is tracked any more", http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "tv-ana", tokens["Ana"], map[string]any{})
	s.viewers(tokens["Ana"])
	s.do("Carl cancels his stream", http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-carl", tokens["Carl"], map[string]any{"options": map[string]any{"removeTorrent": false}})
	s.do("a start without a release fails and frees the slot", http.MethodPost, "/api/v1/debrid/stream/start", "tv-dana", tokens["Dana"], map[string]any{
		"mediaId": 4, "episodeNumber": 1, "aniDBEpisode": "1", "playbackType": "externalPlayerLink", "clientId": "tv-dana",
	})
	s.viewers(tokens["Ana"])
	start("Bob starts again", "Bob", 2, "externalPlayerLink")
	tracking("Dana tracks an episode without a stream", "Dana", "start", map[string]any{"mediaId": 4, "episodeNumber": 2, "clientId": "tv-dana"})
	tracking("a late cancel of the previous episode keeps the next one", "Dana", "cancel", map[string]any{"mediaId": 4, "episodeNumber": 1})
	s.do("a cancel without a stream", http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-bob", tokens["Bob"], map[string]any{"options": nil})
	s.viewers(tokens["Ana"])

	s.r.out = s.out
	s.r.check(t, "playback_viewer_sessions_characterization.golden")
}
