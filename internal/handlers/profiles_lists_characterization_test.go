package handlers

// Characterization tests of the per-profile lists through their HTTP routes (refactor step
// S-17d, PR 1 of the grouped refactor). They lock the exact JSON the web and the TV get from the
// list, custom list, favourite, entry editor, recently watched, activity, import and export
// endpoints, and the playlist endpoints, before the lists move into the library module. The
// expected answers are golden files in testdata/; regenerate them only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/profiles"
	"seanime/internal/profiles/profilestest"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// volatileKeys are JSON keys whose values are times or random: they are replaced by a marker
// (keeping whether they were empty) so the golden files don't depend on the clock.
var volatileKeys = map[string]bool{
	"createdAt": true, "updatedAt": true, "exportedAt": true, "timeAdded": true, "timeUpdated": true,
	"lastWatchedAt": true, "watchedAt": true, "time_added": true, "time_updated": true,
}

func normalizeVolatile(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if volatileKeys[k] {
				switch x := val.(type) {
				case float64:
					if x != 0 {
						t[k] = "<time>"
					}
				case string:
					if x != "" {
						t[k] = "<time>"
					}
				}
				continue
			}
			t[k] = normalizeVolatile(val)
			if k == "entries" {
				sortEntriesByMedia(t[k])
			}
		}
		return t
	case []any:
		for i := range t {
			t[i] = normalizeVolatile(t[i])
		}
		return t
	}
	return v
}

// sortEntriesByMedia orders a list of entries by media id. Entries are stored "most recently
// updated first" with times in whole seconds, so two edits in the same second keep their insertion
// order and two edits across a second boundary don't: the order depends on the clock, not on the
// code, and would make the golden file flaky.
func sortEntriesByMedia(v any) {
	list, ok := v.([]any)
	if !ok {
		return
	}
	mediaID := func(e any) float64 {
		m, _ := e.(map[string]any)
		if id, ok := m["mediaId"].(float64); ok {
			return id
		}
		if media, ok := m["media"].(map[string]any); ok {
			id, _ := media["id"].(float64)
			return id
		}
		return 0
	}
	sort.SliceStable(list, func(i, j int) bool { return mediaID(list[i]) < mediaID(list[j]) })
}

// charRecorder sends requests and writes one "METHOD path -> status" line and the normalized
// JSON body per request, so the whole flow is one golden file.
type charRecorder struct {
	env *profilesTestEnv
	out bytes.Buffer
	// replace hides values that change on every run (e.g. a test server's URL) in the output.
	replace map[string]string
}

func (r *charRecorder) raw(method, path, clientID, token string, body any) (int, []byte) {
	r.env.t.Helper()
	var rdr *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = strings.NewReader(string(b))
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:43211"+path, rdr)
	req.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if clientID != "" {
		req.Header.Set(clientIdHeaderName, clientID)
		req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(r.env.app, clientID))
	}
	if token != "" {
		req.Header.Set(profiles.HeaderName, token)
	}
	rec := httptest.NewRecorder()
	r.env.e.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// do records the request and returns the decoded body.
func (r *charRecorder) do(method, path, clientID, token string, body any) (int, any) {
	r.env.t.Helper()
	code, b := r.raw(method, path, clientID, token, body)
	var decoded any
	if len(bytes.TrimSpace(b)) > 0 {
		require.NoError(r.env.t, json.Unmarshal(b, &decoded), "%s %s: %s", method, path, b)
	}
	// Normalize a separate copy: the caller gets the real values (an export is imported back).
	var copied any
	if len(bytes.TrimSpace(b)) > 0 {
		require.NoError(r.env.t, json.Unmarshal(b, &copied))
	}
	norm, err := json.MarshalIndent(normalizeVolatile(copied), "", "  ")
	require.NoError(r.env.t, err)
	r.out.WriteString(method + " " + path + " -> " + http.StatusText(code) + "\n")
	for from, to := range r.replace {
		norm = bytes.ReplaceAll(norm, []byte(from), []byte(to))
	}
	r.out.Write(norm)
	r.out.WriteString("\n\n")
	return code, decoded
}

func (r *charRecorder) check(t *testing.T, name string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, r.out.Bytes(), 0o644))
		return
	}
	if dump := os.Getenv("CHAR_DUMP_DIR"); dump != "" {
		_ = os.WriteFile(filepath.Join(dump, name), r.out.Bytes(), 0o644)
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), r.out.String(), "the answers changed (golden file %s)", path)
}

func TestCharacterizationProfileListsEndpoints(t *testing.T) {
	env, _ := newM2Env(t)
	ana, tokA := env.session("Ana", "tv")
	bruno, tokB := env.session("Bruno", "web")
	r := &charRecorder{env: env}

	// Without a profile, every list endpoint answers 401 PROFILE_REQUIRED.
	r.do("GET", "/api/v1/profiles/me/lists", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/me/favourites", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/me/activity", "tv", "", nil)

	// List entries through the AniList-shaped endpoint and the entry editor.
	r.do("POST", "/api/v1/anilist/list-entry", "tv", tokA, map[string]any{"mediaId": profilestest.MediaAlpha, "status": "CURRENT", "progress": 2, "type": "anime"})
	r.do("POST", "/api/v1/anilist/list-entry", "tv", tokA, map[string]any{"mediaId": profilestest.MediaDelta, "status": "PLANNING", "type": "anime"})
	r.do("GET", "/api/v1/profiles/me/entries/1001", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/entries/1003", "tv", tokA, nil)   // not in the list: null
	r.do("GET", "/api/v1/profiles/me/entries/abc", "tv", tokA, nil)    // bad id
	r.do("GET", "/api/v1/profiles/me/entries/424242", "tv", tokA, nil) // unknown media
	r.do("PATCH", "/api/v1/profiles/me/entries/1001", "tv", tokA, map[string]any{
		"status": "COMPLETED", "progress": 12, "score": 85, "repeat": 1, "private": true, "notes": "Good",
		"startedAt": map[string]any{"year": 2024, "month": 1, "day": 2}, "completedAt": map[string]any{"year": 2024, "month": 3},
	})
	r.do("PATCH", "/api/v1/profiles/me/entries/1001", "tv", tokA, map[string]any{"status": "NOPE"})
	r.do("PATCH", "/api/v1/profiles/me/entries/1005", "tv", tokA, map[string]any{"progress": 1})
	r.do("GET", "/api/v1/anilist/collection", "tv", tokA, nil)

	// Custom lists: create, duplicate, bad name, rename, move, add and remove items, delete.
	r.do("POST", "/api/v1/profiles/me/lists", "tv", tokA, map[string]any{"name": "Favourites of 2024"})
	r.do("POST", "/api/v1/profiles/me/lists", "tv", tokA, map[string]any{"name": "Later"})
	r.do("POST", "/api/v1/profiles/me/lists", "tv", tokA, map[string]any{"name": "later"})
	r.do("POST", "/api/v1/profiles/me/lists", "tv", tokA, map[string]any{"name": "   "})
	_, lists := r.do("GET", "/api/v1/profiles/me/lists", "tv", tokA, nil)
	ids := map[string]string{}
	for _, l := range lists.(map[string]any)["data"].([]any) {
		m := l.(map[string]any)
		ids[m["name"].(string)] = itoa(int64(m["id"].(float64)))
	}
	first, later := ids["Favourites of 2024"], ids["Later"]
	r.do("POST", "/api/v1/profiles/me/lists/"+first+"/items/1001", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/lists/"+first+"/items/1004", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/lists/"+later+"/items/1004", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/lists/"+first+"/items/1006", "tv", tokA, nil) // not in the list
	r.do("POST", "/api/v1/profiles/me/lists/999/items/1001", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/lists/"+first+"/items/1001", "web", tokB, nil) // another profile's list
	r.do("PATCH", "/api/v1/profiles/me/lists/"+later, "tv", tokA, map[string]any{"name": "Soon", "position": 0})
	r.do("PATCH", "/api/v1/profiles/me/lists/"+later, "tv", tokA, map[string]any{"name": "favourites of 2024"})
	r.do("DELETE", "/api/v1/profiles/me/lists/"+first+"/items/1004", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/entries/1004", "tv", tokA, nil)
	r.do("GET", "/api/v1/anilist/collection", "tv", tokA, nil)
	r.do("DELETE", "/api/v1/profiles/me/lists/"+later, "tv", tokA, nil)
	r.do("DELETE", "/api/v1/profiles/me/lists/"+later, "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/lists", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/lists", "web", tokB, nil)

	// Favourites.
	r.do("POST", "/api/v1/profiles/me/favourites/ANIME/1004", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/favourites/anime/1001", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/favourites/CHARACTER/55", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/favourites/song/1", "tv", tokA, nil)
	r.do("POST", "/api/v1/profiles/me/favourites/anime/0", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/favourites", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/favourites?kind=character", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/favourites?kind=song", "tv", tokA, nil)
	r.do("DELETE", "/api/v1/profiles/me/favourites/ANIME/1004", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/favourites?kind=ANIME", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/favourites", "web", tokB, nil)

	// Continue watching feeds "recently watched".
	r.do("PATCH", "/api/v1/continuity/item", "tv", tokA, map[string]any{"options": map[string]any{"mediaId": 1004, "episodeNumber": 3, "currentTime": 300, "duration": 1440, "kind": "onlinestream"}})
	r.do("GET", "/api/v1/profiles/me/recently-watched", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/recently-watched?limit=1", "tv", tokA, nil)

	// The activity log.
	r.do("GET", "/api/v1/profiles/me/activity", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/activity?limit=2", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/activity", "web", tokB, nil)

	// Export, then import into another profile (merge and replace), and the import errors.
	_, exp := r.do("GET", "/api/v1/profiles/"+itoa(ana.ID)+"/export", "web", tokB, nil)
	r.do("GET", "/api/v1/profiles/999/export", "web", tokB, nil)
	data := exp.(map[string]any)["data"]
	// Import in a fixed order (see sortEntriesByMedia): the import gives new ids in input order.
	sortEntriesByMedia(data.(map[string]any)["entries"])
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/json", "web", tokB, map[string]any{"mode": "merge", "data": data})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/json", "web", tokB, map[string]any{"mode": "replace", "data": data})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/json", "web", tokB, map[string]any{"mode": "merge", "data": map[string]any{"format": "other"}})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/json", "web", tokB, map[string]any{"mode": "merge"})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/json", "web", tokB, map[string]any{"mode": "merge", "data": map[string]any{"MediaListCollection": map[string]any{"lists": []any{}}}})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/server-account", "web", tokB, map[string]any{})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/anilist", "web", tokB, map[string]any{"username": "x"})
	r.do("POST", "/api/v1/profiles/"+itoa(bruno.ID)+"/import/anilist", "web", tokB, map[string]any{"username": profilestest.FixtureUserName, "mode": "merge", "favourites": false})
	r.do("GET", "/api/v1/profiles/me/lists", "web", tokB, nil)
	r.do("GET", "/api/v1/profiles/me/favourites", "web", tokB, nil)
	r.do("GET", "/api/v1/anilist/collection", "web", tokB, nil)
	r.do("GET", "/api/v1/profiles/"+itoa(bruno.ID)+"/export", "web", tokB, nil)

	// Deleting a profile forgets its list (the next profile gets an empty one).
	r.do("DELETE", "/api/v1/profiles/"+itoa(bruno.ID), "tv", tokA, nil)

	r.check(t, "profile_lists_characterization.golden")
}

func TestCharacterizationPlaylistEndpoints(t *testing.T) {
	env, _ := newM2Env(t)
	_, tokA := env.session("Ana", "tv")
	r := &charRecorder{env: env}

	ep := func(n int) map[string]any {
		return map[string]any{"episode": map[string]any{"episodeNumber": n, "progressNumber": n, "displayTitle": "Episode " + itoa(int64(n)), "type": "main"}, "isCompleted": false, "watchType": ""}
	}
	r.do("GET", "/api/v1/playlists", "tv", tokA, nil)
	r.do("POST", "/api/v1/playlist", "tv", tokA, map[string]any{"name": "Weekend", "episodes": []any{ep(1), ep(2)}})
	r.do("POST", "/api/v1/playlist", "tv", tokA, map[string]any{"name": "Weekend", "episodes": []any{}})
	_, lists := r.do("GET", "/api/v1/playlists", "tv", tokA, nil)
	var dbIDs []float64
	for _, p := range lists.(map[string]any)["data"].([]any) {
		dbIDs = append(dbIDs, p.(map[string]any)["dbId"].(float64))
	}
	sort.Float64s(dbIDs)
	require.Len(t, dbIDs, 2)
	r.do("PATCH", "/api/v1/playlist", "tv", tokA, map[string]any{"dbId": dbIDs[0], "name": "Renamed", "episodes": []any{ep(3)}})
	r.do("PATCH", "/api/v1/playlist", "tv", tokA, map[string]any{"dbId": 999, "name": "Nope", "episodes": []any{}})
	r.do("DELETE", "/api/v1/playlist", "tv", tokA, map[string]any{"dbId": dbIDs[1]})
	r.do("DELETE", "/api/v1/playlist", "tv", tokA, map[string]any{"dbId": 999})
	r.do("GET", "/api/v1/playlists", "tv", tokA, nil)

	r.check(t, "playlists_characterization.golden")
}
