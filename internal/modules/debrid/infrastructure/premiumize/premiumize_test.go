package premiumize

// Characterization tests (refactor step S-13): how the Premiumize adapter builds its requests,
// maps Premiumize's answers and keeps the transfer → info hash map in its HashStore today. A
// fake API on httptest; no real Premiumize, no real key.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"seanime/internal/constants"
	debrid "seanime/internal/modules/debrid/contracts"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKey = "test-key"

type seenRequest struct {
	method, path, rawQuery, auth, userAgent, contentType string
	form                                                 url.Values
}

type fakeHashStore struct {
	mu      sync.Mutex
	rows    map[string]string
	saved   []string
	deleted []string
}

func (s *fakeHashStore) LoadAll() (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for k, v := range s.rows {
		out[k] = v
	}
	return out, nil
}

func (s *fakeHashStore) Save(transferId, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, transferId+"="+hash)
}

func (s *fakeHashStore) Delete(transferId string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, transferId)
}

func newFake(t *testing.T, store HashStore, handle func(w http.ResponseWriter, r *http.Request)) (*Premiumize, func() []seenRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(b))
		mu.Lock()
		seen = append(seen, seenRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("User-Agent"), r.Header.Get("Content-Type"), form})
		mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	logger := zerolog.Nop()
	p := NewPremiumize(&logger, store).(*Premiumize)
	p.baseUrl = srv.URL
	return p, func() []seenRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenRequest(nil), seen...)
	}
}

func reply(w http.ResponseWriter, v map[string]any) {
	v["status"] = "success"
	_ = json.NewEncoder(w).Encode(v)
}

func TestGetSettings(t *testing.T) {
	p, _ := newFake(t, nil, nil)
	assert.Equal(t, debrid.Settings{ID: "premiumize", Name: "Premiumize"}, p.GetSettings())
}

func TestAuthenticate_ChecksTheAccount(t *testing.T) {
	p, seen := newFake(t, nil, func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{}) })
	require.NoError(t, p.Authenticate(testKey))

	reqs := seen()
	require.Len(t, reqs, 1)
	assert.Equal(t, "GET", reqs[0].method)
	assert.Equal(t, "/account/info", reqs[0].path)
	assert.Equal(t, "", reqs[0].rawQuery)
	assert.Equal(t, "Bearer "+testKey, reqs[0].auth)
	assert.Equal(t, "Seanime/"+constants.Version, reqs[0].userAgent)
	assert.Empty(t, reqs[0].contentType)
}

func TestAuthenticate_Fails(t *testing.T) {
	p, _ := newFake(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "message": "Not logged in."})
	})
	err := p.Authenticate(testKey)
	assert.ErrorIs(t, err, debrid.ErrFailedToAuthenticate)
	assert.Equal(t, "failed to authenticate: api returned error: Not logged in.", err.Error())
}

func TestAddTorrent_PostsTheMagnetAndRemembersItsHash(t *testing.T) {
	store := &fakeHashStore{}
	p, seen := newFake(t, store, func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"id": "tr-1", "name": "Show"})
	})
	require.NoError(t, p.Authenticate(testKey))

	magnet := "magnet:?xt=urn:btih:ABCDEF0123&dn=Show"
	id, err := p.AddTorrent(debrid.AddTorrentOptions{MagnetLink: magnet})
	require.NoError(t, err)
	assert.Equal(t, "tr-1", id)

	reqs := seen()
	require.Len(t, reqs, 2)
	assert.Equal(t, "POST", reqs[1].method)
	assert.Equal(t, "/transfer/create", reqs[1].path)
	assert.Equal(t, "application/x-www-form-urlencoded", reqs[1].contentType)
	assert.Equal(t, url.Values{"src": {magnet}}, reqs[1].form)
	assert.Equal(t, []string{"tr-1=abcdef0123"}, store.saved, "the hash from the magnet, in lower case")

	// The same torrent again: the remembered transfer, no request.
	id, err = p.AddTorrent(debrid.AddTorrentOptions{MagnetLink: magnet, InfoHash: "abcdef0123"})
	require.NoError(t, err)
	assert.Equal(t, "tr-1", id)
	assert.Len(t, seen(), 2)
}

func TestHashStore_SeedsTheTransfersAtStart(t *testing.T) {
	store := &fakeHashStore{rows: map[string]string{"tr-9": "feed"}}
	p, seen := newFake(t, store, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/transfer/list" {
			reply(w, map[string]any{"transfers": []map[string]any{
				{"id": "tr-9", "name": "Show", "status": "running", "progress": 0.42},
				{"id": "tr-10", "name": "Other", "status": "finished", "progress": 1},
			}})
			return
		}
		reply(w, map[string]any{})
	})
	require.NoError(t, p.Authenticate(testKey))

	id, err := p.AddTorrent(debrid.AddTorrentOptions{InfoHash: "feed"})
	require.NoError(t, err)
	assert.Equal(t, "tr-9", id)

	got, err := p.GetTorrents()
	require.NoError(t, err)
	assert.Equal(t, []*debrid.TorrentItem{
		{ID: "tr-9", Name: "Show", Hash: "feed", CompletionPercentage: 42, Status: debrid.TorrentItemStatusDownloading},
		{ID: "tr-10", Name: "Other", CompletionPercentage: 100, Status: debrid.TorrentItemStatusCompleted, IsReady: true},
	}, got)
	reqs := seen()
	assert.Equal(t, "/transfer/list", reqs[len(reqs)-1].path)
}

func TestDeleteTorrent_PostsTheIdAndForgetsTheHash(t *testing.T) {
	store := &fakeHashStore{rows: map[string]string{"tr-9": "feed"}}
	p, seen := newFake(t, store, func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{}) })
	require.NoError(t, p.Authenticate(testKey))

	require.NoError(t, p.DeleteTorrent("tr-9"))
	reqs := seen()
	assert.Equal(t, "/transfer/delete", reqs[1].path)
	assert.Equal(t, url.Values{"id": {"tr-9"}}, reqs[1].form)
	assert.Equal(t, []string{"tr-9"}, store.deleted)
	_, found := p.findExistingTransferId("feed")
	assert.False(t, found)
}

func TestToDebridTorrentStatus(t *testing.T) {
	for status, want := range map[string]debrid.TorrentItemStatus{
		"queued": debrid.TorrentItemStatusStalled, "running": debrid.TorrentItemStatusDownloading,
		"finished": debrid.TorrentItemStatusCompleted, "seeding": debrid.TorrentItemStatusSeeding,
		"error": debrid.TorrentItemStatusError, "deleted": debrid.TorrentItemStatusOther,
	} {
		assert.Equal(t, want, toDebridTorrentStatus(status), status)
	}
}

func TestExtractInfoHash(t *testing.T) {
	assert.Equal(t, "abcdef0123", extractInfoHash("magnet:?xt=urn:btih:ABCDEF0123&dn=x"))
	assert.Equal(t, "", extractInfoHash("https://example.com/file.torrent"))
}
