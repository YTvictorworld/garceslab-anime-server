package host

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// get is env.rawCall for a GET, with the body trimmed.
func (env *profilesTestEnv) get(path, clientID, token string) (int, string) {
	env.t.Helper()
	code, body := env.rawCall("GET", path, clientID, token, nil)
	return code, strings.TrimSpace(body)
}

// The per-episode resume positions (GET /continuity/episodes/{mediaId} and
// GET /continuity/episodes?mediaIds=…): each episode keeps its own position (opening episode 5
// doesn't lose episode 6's, as the per-media /continuity/item does), only the current profile's,
// empty when its watch continuity is off, and reading them writes nothing (#51, TV #122).
func TestContinuityEpisodeProgressRoutes(t *testing.T) {
	env, _ := newM2Env(t)
	ana, tokA := env.session("Ana", "tv")
	_, tokB := env.session("Bruno", "web")

	save := func(client, tok string, media, ep int, current float64) {
		t.Helper()
		code, res := env.call("PATCH", "/api/v1/continuity/item", client, tok, map[string]any{"options": map[string]any{
			"mediaId": media, "episodeNumber": ep, "currentTime": current, "duration": 1400, "kind": "onlinestream"}})
		require.Equal(t, 200, code, res)
	}

	// Nothing watched yet: empty lists.
	code, body := env.get("/api/v1/continuity/episodes/1001", "tv", tokA)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":[]}`, body)
	code, body = env.get("/api/v1/continuity/episodes?mediaIds=1001,1002", "tv", tokA)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":{"1001":[],"1002":[]}}`, body)

	// Ana watches episode 6, then opens episode 5 for 30 s (the production case).
	save("tv", tokA, 1001, 6, 700)
	save("tv", tokA, 1001, 5, 30)
	save("tv", tokA, 1002, 1, 1300)
	// Bruno watches another episode of the same anime.
	save("web", tokB, 1001, 2, 111)

	// The per-media item now is episode 5 (too early to offer a resume): episode 6's position is
	// gone from it.
	code, res := env.call("GET", "/api/v1/continuity/item/1001", "tv", tokA, nil)
	require.Equal(t, 200, code, res)
	assert.Equal(t, false, dataMap(t, res)["found"])
	lastEp := 0
	require.NoError(t, env.app.ProfilesParts.DB.Gorm().Raw("SELECT episode_number FROM watch_history WHERE profile_id = ? AND media_id = 1001", ana.ID).Scan(&lastEp).Error)
	assert.Equal(t, 5, lastEp)

	var updatedAt []int64
	require.NoError(t, env.app.ProfilesParts.DB.Gorm().Raw("SELECT updated_at FROM episode_progress WHERE profile_id = ? AND media_id = 1001 ORDER BY episode_number", ana.ID).Scan(&updatedAt).Error)
	require.Len(t, updatedAt, 2)
	ep5 := `{"episodeNumber":5,"positionSec":30,"duration":1400,"completed":false,"updatedAt":` + strconv.FormatInt(updatedAt[0], 10) + `}`
	ep6 := `{"episodeNumber":6,"positionSec":700,"duration":1400,"completed":false,"updatedAt":` + strconv.FormatInt(updatedAt[1], 10) + `}`

	auditBefore := countRows(t, env, "profile_audit")
	progressBefore := countRows(t, env, "episode_progress")
	historyBefore := countRows(t, env, "watch_history")

	code, body = env.get("/api/v1/continuity/episodes/1001", "tv", tokA)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":[`+ep5+`,`+ep6+`]}`, body, "episode 6 keeps its position, sorted by episode")

	code, body = env.get("/api/v1/continuity/episodes?mediaIds=1002,1001,1001,%201003", "tv", tokA)
	require.Equal(t, 200, code, body)
	assert.Contains(t, body, `"1001":[`+ep5+`,`+ep6+`]`)
	assert.Contains(t, body, `"1002":[{"episodeNumber":1,"positionSec":1300,"duration":1400,"completed":true,`)
	assert.Contains(t, body, `"1003":[]`)

	// Bruno sees only his own episode, never Ana's.
	code, res = env.call("GET", "/api/v1/continuity/episodes/1001", "web", tokB, nil)
	require.Equal(t, 200, code, res)
	list := res["data"].([]any)
	require.Len(t, list, 1)
	assert.Equal(t, float64(2), list[0].(map[string]any)["episodeNumber"])
	code, body = env.get("/api/v1/continuity/episodes?mediaIds=1001,1002", "web", tokB)
	require.Equal(t, 200, code, body)
	assert.NotContains(t, body, `"episodeNumber":5`)
	assert.NotContains(t, body, `"episodeNumber":6`)
	assert.Contains(t, body, `"1002":[]`)

	// Read-only: no audit entry, no watch history change.
	assert.Equal(t, auditBefore, countRows(t, env, "profile_audit"))
	assert.Equal(t, progressBefore, countRows(t, env, "episode_progress"))
	assert.Equal(t, historyBefore, countRows(t, env, "watch_history"))

	// Bruno switches his watch continuity off: his lists are empty, Ana's are not.
	code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tokB, map[string]any{"library": map[string]any{"enableWatchContinuity": false}})
	require.Equal(t, 200, code, res)
	code, body = env.get("/api/v1/continuity/episodes/1001", "web", tokB)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":[]}`, body)
	code, body = env.get("/api/v1/continuity/episodes?mediaIds=1001", "web", tokB)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":{"1001":[]}}`, body)
	code, body = env.get("/api/v1/continuity/episodes/1001", "tv", tokA)
	require.Equal(t, 200, code, body)
	assert.Equal(t, `{"data":[`+ep5+`,`+ep6+`]}`, body)

	// Without a profile: refused, like the other continuity routes.
	code, res = env.call("GET", "/api/v1/continuity/episodes/1001", "tv", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Equal(t, "PROFILE_REQUIRED", res["error"])
	code, res = env.call("GET", "/api/v1/continuity/episodes?mediaIds=1001", "tv", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Equal(t, "PROFILE_REQUIRED", res["error"])
}

func TestContinuityEpisodeProgressRoutesValidateIDs(t *testing.T) {
	env, _ := newM2Env(t)
	_, tok := env.session("Ana", "tv")

	ids := make([]string, 0, 101)
	for i := 1; i <= 101; i++ {
		ids = append(ids, strconv.Itoa(i))
	}
	for _, path := range []string{
		"/api/v1/continuity/episodes/abc",
		"/api/v1/continuity/episodes/0",
		"/api/v1/continuity/episodes/-3",
		"/api/v1/continuity/episodes/99999999999",
		"/api/v1/continuity/episodes?mediaIds=1,x",
		"/api/v1/continuity/episodes?mediaIds=1,-2",
		"/api/v1/continuity/episodes?mediaIds=1.5",
		"/api/v1/continuity/episodes?mediaIds=" + strings.Join(ids, ","),
	} {
		code, body := env.get(path, "tv", tok)
		assert.Equal(t, http.StatusBadRequest, code, "%s: %s", path, body)
	}

	// At most 100 different IDs; repeats count once, empty items are skipped.
	code, body := env.get("/api/v1/continuity/episodes?mediaIds="+strings.Join(ids[:100], ",")+",1,,", "tv", tok)
	require.Equal(t, 200, code, body)
	assert.Equal(t, 100, strings.Count(body, `":[]`))

	// No IDs: an empty object.
	for _, path := range []string{"/api/v1/continuity/episodes", "/api/v1/continuity/episodes?mediaIds=", "/api/v1/continuity/episodes?mediaIds=,"} {
		code, body = env.get(path, "tv", tok)
		require.Equal(t, 200, code, body)
		assert.Equal(t, `{"data":{}}`, body, path)
	}
}

func countRows(t *testing.T, env *profilesTestEnv, table string) int {
	t.Helper()
	n := 0
	require.NoError(t, env.app.ProfilesParts.DB.Gorm().Raw("SELECT COUNT(*) FROM "+table).Scan(&n).Error)
	return n
}
