package continuity

import (
	"context"
	"errors"
	"seanime/internal/database/db_bridge"
	"seanime/internal/hook"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/releases/localfile"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the continuity manager (refactor step S-17c moves it to the library
// module). They lock what it does today, right or wrong, with a fake history store (the one
// profiles plugs in) and a private hook manager; nothing touches real data.

type ctxKey struct{}

// fakeHistoryStore is an in-memory HistoryStore that records the profile carried by each call's
// context and can fail or panic on demand.
type fakeHistoryStore struct {
	mu       sync.Mutex
	items    map[int]*WatchHistoryItem
	ctxs     []any
	trims    []int
	failAll  error
	failGet  error
	failSet  error
	failDel  error
	failTrim error
	panicGet bool
}

func newFakeHistoryStore() *fakeHistoryStore {
	return &fakeHistoryStore{items: map[int]*WatchHistoryItem{}}
}

func (s *fakeHistoryStore) seen(ctx context.Context) {
	s.ctxs = append(s.ctxs, ctx.Value(ctxKey{}))
}

func (s *fakeHistoryStore) All(ctx context.Context) (map[int]*WatchHistoryItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen(ctx)
	if s.failAll != nil {
		return nil, s.failAll
	}
	ret := map[int]*WatchHistoryItem{}
	for k, v := range s.items {
		c := *v
		ret[k] = &c
	}
	return ret, nil
}

func (s *fakeHistoryStore) Get(ctx context.Context, mediaId int) (*WatchHistoryItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen(ctx)
	if s.panicGet {
		panic("store exploded")
	}
	if s.failGet != nil {
		return nil, false, s.failGet
	}
	v, ok := s.items[mediaId]
	if !ok {
		return nil, false, nil
	}
	c := *v
	return &c, true, nil
}

func (s *fakeHistoryStore) Set(ctx context.Context, item *WatchHistoryItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen(ctx)
	if s.failSet != nil {
		return s.failSet
	}
	c := *item
	s.items[item.MediaId] = &c
	return nil
}

func (s *fakeHistoryStore) Delete(ctx context.Context, mediaId int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen(ctx)
	if s.failDel != nil {
		return s.failDel
	}
	delete(s.items, mediaId)
	return nil
}

func (s *fakeHistoryStore) Trim(ctx context.Context, max int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen(ctx)
	s.trims = append(s.trims, max)
	return s.failTrim
}

func (s *fakeHistoryStore) put(item *WatchHistoryItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := *item
	s.items[item.MediaId] = &c
}

func (s *fakeHistoryStore) get(mediaID int) *WatchHistoryItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.items[mediaID]
}

// useTestHookManager swaps the global hook manager for a private one during the test.
func useTestHookManager(t *testing.T) hook.Manager {
	t.Helper()
	prev := hook.GlobalHookManager
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prev) })
	return hm
}

func newStoreTestManager(t *testing.T) (*Manager, *fakeHistoryStore) {
	t.Helper()
	m, _ := newHistoryTestManager(t)
	s := newFakeHistoryStore()
	m.SetHistoryStore(s, func() context.Context { return context.WithValue(context.Background(), ctxKey{}, "owner") }, nil)
	return m, s
}

// A nil manager is safe to call; a new one has continuity switched off.
func TestContinuityCharacterizationNilManagerAndDefaults(t *testing.T) {
	var nilManager *Manager
	assert.NotPanics(t, func() {
		nilManager.SetSettings(&Settings{WatchContinuityEnabled: true})
		nilManager.SetExternalPlayerEpisodeDetails(&ExternalPlayerEpisodeDetails{MediaId: 1})
		nilManager.SetHistoryStore(newFakeHistoryStore(), nil, nil)
	})
	assert.Nil(t, nilManager.GetSettings())
	assert.Nil(t, nilManager.GetSettingsCtx(context.Background()))

	m, _ := newHistoryTestManager(t)
	assert.Equal(t, &Settings{WatchContinuityEnabled: false}, m.GetSettings())

	m.SetSettings(nil)
	assert.NotNil(t, m.GetSettings(), "nil settings are ignored")
	m.SetHistoryStore(nil, nil, nil)
	assert.IsType(t, &fileCacheHistoryStore{}, m.store, "a nil store is ignored")
}

// With a per-profile settings function, its answer wins; when it returns nil the global settings
// are used. GetSettings asks with the background context (the playback owner's).
func TestContinuityCharacterizationPerProfileSettings(t *testing.T) {
	m, _ := newHistoryTestManager(t)
	m.SetSettings(&Settings{WatchContinuityEnabled: true})

	var asked []any
	m.SetHistoryStore(newFakeHistoryStore(),
		func() context.Context { return context.WithValue(context.Background(), ctxKey{}, "owner") },
		func(ctx context.Context) *Settings {
			asked = append(asked, ctx.Value(ctxKey{}))
			if ctx.Value(ctxKey{}) == "kid" {
				return &Settings{WatchContinuityEnabled: false}
			}
			return nil
		})

	assert.False(t, m.GetSettingsCtx(context.WithValue(context.Background(), ctxKey{}, "kid")).WatchContinuityEnabled)
	assert.True(t, m.GetSettingsCtx(context.Background()).WatchContinuityEnabled, "nil falls back to the global settings")
	assert.True(t, m.GetSettings().WatchContinuityEnabled)
	assert.Equal(t, []any{"kid", nil, "owner"}, asked)
}

// The calls without a context use the background context of SetHistoryStore; the *Ctx ones
// pass theirs through.
func TestContinuityCharacterizationBackgroundContext(t *testing.T) {
	m, s := newStoreTestManager(t)

	require.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 1, EpisodeNumber: 1, CurrentTime: 50, Duration: 100}))
	_ = m.GetWatchHistory()
	_ = m.GetWatchHistoryItem(1)
	require.NoError(t, m.DeleteWatchHistoryItem(1))
	ctx := context.WithValue(context.Background(), ctxKey{}, "viewer")
	_ = m.GetWatchHistoryCtx(ctx)

	assert.Equal(t, []any{"owner", "owner", "owner", "owner", "owner", "owner", "viewer"}, s.ctxs,
		"update = get + set + trim; then all, get, delete; then the viewer's all")
}

// UpdateWatchHistoryItem saves even with continuity switched off. A new item gets the kind,
// file, episode, position and duration of the options and both times set to now, then the
// history is trimmed to 100 items. An existing item keeps its file path and time_added (only the
// kind, episode, position, duration and update time change), and no trim runs.
func TestContinuityCharacterizationUpdateWatchHistoryItem(t *testing.T) {
	m, s := newStoreTestManager(t)
	assert.False(t, m.GetSettings().WatchContinuityEnabled)

	before := time.Now()
	require.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{
		Kind: MediastreamKind, Filepath: "/library/a.mkv", MediaId: 7, EpisodeNumber: 2, CurrentTime: 30, Duration: 100}))
	got := s.get(7)
	require.NotNil(t, got)
	assert.Equal(t, MediastreamKind, got.Kind)
	assert.Equal(t, "/library/a.mkv", got.Filepath)
	assert.Equal(t, 2, got.EpisodeNumber)
	assert.False(t, got.TimeAdded.Before(before))
	assert.False(t, got.TimeUpdated.Before(before))
	assert.Equal(t, []int{MaxWatchHistoryItems}, s.trims)

	added := got.TimeAdded
	require.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{
		Kind: OnlinestreamKind, Filepath: "/library/b.mkv", MediaId: 7, EpisodeNumber: 3, CurrentTime: 40, Duration: 120}))
	got = s.get(7)
	assert.Equal(t, OnlinestreamKind, got.Kind)
	assert.Equal(t, "/library/a.mkv", got.Filepath, "the file path of an existing item is never updated")
	assert.Equal(t, 3, got.EpisodeNumber)
	assert.Equal(t, 40.0, got.CurrentTime)
	assert.Equal(t, 120.0, got.Duration)
	assert.Equal(t, added, got.TimeAdded)
	assert.Equal(t, []int{MaxWatchHistoryItems}, s.trims, "no trim when the item already existed")
}

// An existing item that is hidden by the ratio rules (finished or barely started) counts as not
// found, so the next update rebuilds it as a new item: a new time_added, the new file path, and a
// trim.
func TestContinuityCharacterizationUpdateOfAHiddenItemStartsOver(t *testing.T) {
	m, s := newStoreTestManager(t)
	old := time.Unix(1_600_000_000, 0)
	s.put(&WatchHistoryItem{Kind: MediastreamKind, Filepath: "/old.mkv", MediaId: 8, EpisodeNumber: 1, CurrentTime: 95, Duration: 100,
		TimeAdded: old, TimeUpdated: old})

	require.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{
		Kind: MediastreamKind, Filepath: "/new.mkv", MediaId: 8, EpisodeNumber: 2, CurrentTime: 10, Duration: 100}))
	got := s.get(8)
	assert.Equal(t, "/new.mkv", got.Filepath)
	assert.True(t, got.TimeAdded.After(old))
	assert.Equal(t, []int{MaxWatchHistoryItems}, s.trims)
}

// GetWatchHistoryItem hides an item below 5 % or at/above 90 % of its duration; an item with no
// duration is always returned. GetWatchHistory (the whole list) applies no such rule.
func TestContinuityCharacterizationRatioRules(t *testing.T) {
	m, s := newStoreTestManager(t)
	items := []struct {
		media    int
		current  float64
		duration float64
		found    bool
	}{
		{1, 4.9, 100, false},
		{2, 5, 100, true},
		{3, 89.9, 100, true},
		{4, 90, 100, false},
		{5, 500, 0, true},
		{6, 0, 0, true},
	}
	for _, it := range items {
		s.put(&WatchHistoryItem{MediaId: it.media, EpisodeNumber: 1, CurrentTime: it.current, Duration: it.duration})
	}
	for _, it := range items {
		resp := m.GetWatchHistoryItem(it.media)
		assert.Equal(t, it.found, resp.Found, "media %d", it.media)
		if !it.found {
			assert.Nil(t, resp.Item, "media %d", it.media)
		}
	}
	assert.Len(t, m.GetWatchHistory(), len(items), "the whole list keeps the hidden ones")
	assert.Equal(t, 0.9, IgnoreRatioThreshold)
	assert.Equal(t, 100, MaxWatchHistoryItems)
}

// Store errors: a failed list read gives a nil history; a failed item read is "not found"; failed
// saves and deletes are wrapped; a failed trim is ignored; a panic in the store is recovered.
func TestContinuityCharacterizationStoreErrors(t *testing.T) {
	m, s := newStoreTestManager(t)
	boom := errors.New("boom")

	s.failAll = boom
	assert.Nil(t, m.GetWatchHistory())

	s.put(&WatchHistoryItem{MediaId: 1, CurrentTime: 50, Duration: 100})
	s.failGet = boom
	assert.False(t, m.GetWatchHistoryItem(1).Found)

	s.failGet = nil
	s.failSet = boom
	err := m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 2, CurrentTime: 50, Duration: 100})
	assert.EqualError(t, err, "continuity: Failed to save watch history item: boom")
	assert.ErrorIs(t, err, boom)

	s.failDel = boom
	err = m.DeleteWatchHistoryItem(1)
	assert.EqualError(t, err, "continuity: Failed to delete watch history item: boom")

	s.failSet = nil
	s.failTrim = boom
	assert.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 3, CurrentTime: 50, Duration: 100}))
	assert.EqualError(t, m.trimWatchHistoryItems(), "continuity: Failed to remove oldest watch history item: boom")

	s.panicGet = true
	var resp *WatchHistoryItemResponse
	assert.NotPanics(t, func() { resp = m.GetWatchHistoryItem(1) })
	require.NotNil(t, resp)
	assert.False(t, resp.Found)
	assert.NotPanics(t, func() { err = m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 4}) })
	assert.NoError(t, err, "the panic is recovered inside the read, so the update goes on as for a new item")
	assert.NotNil(t, s.get(4))
}

// The "item requested" hook can answer instead of the store (its item is returned as is, with no
// ratio rule; a nil item means "not found"). The "item updated" hook receives the saved item.
func TestContinuityCharacterizationItemHooks(t *testing.T) {
	hm := useTestHookManager(t)
	m, s := newStoreTestManager(t)
	s.put(&WatchHistoryItem{MediaId: 1, EpisodeNumber: 1, CurrentTime: 50, Duration: 100})

	var requested []int
	hm.OnWatchHistoryItemRequested().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryItemRequestedEvent)
		requested = append(requested, e.MediaId)
		assert.Nil(t, e.WatchHistoryItem, "the event carries no item")
		switch e.MediaId {
		case 10:
			e.WatchHistoryItem = &WatchHistoryItem{MediaId: 10, EpisodeNumber: 4, CurrentTime: 99, Duration: 100}
			e.PreventDefault()
		case 11:
			e.PreventDefault()
		}
		return e.Next()
	})
	var updated []*WatchHistoryItem
	hm.OnWatchHistoryItemUpdated().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryItemUpdatedEvent)
		updated = append(updated, e.WatchHistoryItem)
		return e.Next()
	})

	resp := m.GetWatchHistoryItem(10)
	assert.True(t, resp.Found)
	assert.Equal(t, 4, resp.Item.EpisodeNumber, "the hook's item skips the 90 % rule")
	assert.False(t, m.GetWatchHistoryItem(11).Found)
	assert.True(t, m.GetWatchHistoryItem(1).Found)
	assert.Equal(t, []int{10, 11, 1}, requested)

	require.NoError(t, m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 10, EpisodeNumber: 5, CurrentTime: 20, Duration: 100}))
	require.Len(t, updated, 1)
	assert.Equal(t, 5, updated[0].EpisodeNumber)
	assert.Equal(t, 5, s.get(10).EpisodeNumber, "the hook's item was updated and saved")
}

// For a stream, the external player hook receives an event whose Episode and MediaId are both
// zero (they are never filled in); preventing the default returns the hook's item.
func TestContinuityCharacterizationExternalPlayerStreamHook(t *testing.T) {
	hm := useTestHookManager(t)
	m, _ := newStoreTestManager(t)
	m.SetSettings(&Settings{WatchContinuityEnabled: true})

	var got []*WatchHistoryStreamEpisodeItemRequestedEvent
	hm.OnWatchHistoryStreamEpisodeItemRequested().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryStreamEpisodeItemRequestedEvent)
		got = append(got, e)
		e.WatchHistoryItem = &WatchHistoryItem{MediaId: 90, EpisodeNumber: 9}
		e.PreventDefault()
		return e.Next()
	})

	resp := m.GetExternalPlayerEpisodeWatchHistoryItem("ignored", true, 9, 90)
	require.Len(t, got, 1)
	assert.Zero(t, got[0].Episode)
	assert.Zero(t, got[0].MediaId)
	assert.True(t, resp.Found)
	assert.Equal(t, 90, resp.Item.MediaId)
}

// For a local file, the hook receives the normalized path and every scanned local file; with no
// local file for the path, or one that isn't a main episode or has no media, nothing is found.
// Updating the external player's position without episode details does nothing.
func TestContinuityCharacterizationExternalPlayerLocalFile(t *testing.T) {
	hm := useTestHookManager(t)
	m, s := newStoreTestManager(t)
	m.SetSettings(&Settings{WatchContinuityEnabled: true})
	resetLocalFilesCache(t)

	lfs := localfile.NewTestLocalFiles(
		localfile.TestLocalFileGroup{LibraryPath: "/library", FilePathTemplate: "/library/show/ep-%ep.mkv", MediaID: 60,
			Episodes: []localfile.TestLocalFileEpisode{{Episode: 1, AniDBEpisode: "S1", Type: localfile.LocalFileTypeSpecial}}},
		localfile.TestLocalFileGroup{LibraryPath: "/library", FilePathTemplate: "/library/other/ep-%ep.mkv", MediaID: 0,
			Episodes: []localfile.TestLocalFileEpisode{{Episode: 2, AniDBEpisode: "2", Type: localfile.LocalFileTypeMain}}},
	)
	_, err := db_bridge.InsertLocalFiles(m.db, lfs)
	require.NoError(t, err)
	s.put(&WatchHistoryItem{MediaId: 60, EpisodeNumber: 1, CurrentTime: 50, Duration: 100})

	var paths []string
	var counts []int
	hm.OnWatchHistoryLocalFileEpisodeItemRequested().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryLocalFileEpisodeItemRequestedEvent)
		paths = append(paths, e.Path)
		counts = append(counts, len(e.LocalFiles))
		return e.Next()
	})

	assert.False(t, m.GetExternalPlayerEpisodeWatchHistoryItem(`/LIBRARY/show/ep-1.mkv`, false, 0, 0).Found, "a special is not a main episode")
	assert.False(t, m.GetExternalPlayerEpisodeWatchHistoryItem("/library/other/ep-2.mkv", false, 0, 0).Found, "no media id")
	assert.False(t, m.GetExternalPlayerEpisodeWatchHistoryItem("/nowhere.mkv", false, 0, 0).Found)
	assert.Equal(t, []string{util.NormalizePath("/LIBRARY/show/ep-1.mkv"), "/library/other/ep-2.mkv", "/nowhere.mkv"}, paths)
	assert.Equal(t, []int{2, 2, 2}, counts)

	m.UpdateExternalPlayerEpisodeWatchHistoryItem(10, 100)
	assert.Equal(t, 1, len(s.items), "no episode details: nothing saved")
}
