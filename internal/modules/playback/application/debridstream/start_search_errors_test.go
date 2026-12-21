package debridstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/shared/httpx"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeRateLimited stands for the torrent search's SEARCH_RATE_LIMITED error (a SearchError of
// internal/torrents/torrent): a coded error with its own text, wrapping the raw rejection.
type fakeRateLimited struct{ cause error }

func (e *fakeRateLimited) Error() string {
	return "Too many searches right now. Wait a minute and try again."
}
func (e *fakeRateLimited) Unwrap() error     { return e.cause }
func (e *fakeRateLimited) ErrorCode() string { return "SEARCH_RATE_LIMITED" }
func (e *fakeRateLimited) IsRetryable() bool { return true }
func (e *fakeRateLimited) ErrorDetails() any { return nil }
func (e *fakeRateLimited) HTTPStatus() int   { return 429 }

// startFailingSearch starts an auto-selected stream whose release search fails with err; it
// returns the start's error and the "failed" stream state sent.
func startFailingSearch(t *testing.T, err error) (error, StreamState) {
	t.Helper()
	repo, ws, _ := newSessionTestRepo(t, newFlowProvider())
	repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
		return nil, err
	}
	startErr := repo.StartStream(context.Background(), &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 3, AniDBEpisode: "3", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true,
	})
	for _, e := range ws.all() {
		if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState && st.Status == StreamStatusFailed {
			return startErr, st
		}
	}
	t.Fatal("no failed stream state")
	return nil, StreamState{}
}

// Garceslab Anime: a rate-limited release search reaches the TV as SEARCH_RATE_LIMITED, with
// its text, in the HTTP answer (429) and in the "failed" stream state; never the raw rejection
// or the provider's name.
func TestStartRateLimitedSearchIsStructured(t *testing.T) {
	raw := errors.New("promise rejected: map[code:RATE_LIMIT_EXCEEDED detail:<nil> issues:<nil> name:APIError status:429]")
	startErr, st := startFailingSearch(t, &fakeRateLimited{cause: raw})

	require.ErrorIs(t, startErr, raw, "the cause stays in the chain, for the log")
	body, err := json.Marshal(httpx.ErrorResponse(startErr))
	require.NoError(t, err)
	require.JSONEq(t, `{"error":"Too many searches right now. Wait a minute and try again.","errorCode":"SEARCH_RATE_LIMITED","retryable":true}`, string(body))
	require.Equal(t, 429, httpx.StatusCodeForError(startErr))

	state, err := json.Marshal(st)
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"failed","torrentName":"-","message":"Too many searches right now. Wait a minute and try again.","errorCode":"SEARCH_RATE_LIMITED","retryable":true}`, string(state))
}

// An extension's raw rejection that reaches the start some other way is never shown either.
func TestStartRawExtensionRejectionIsHidden(t *testing.T) {
	for _, raw := range []error{
		fmt.Errorf("auto-select: %w", errors.New("promise rejected: map[code:BOOM name:APIError status:500]")),
		errors.New("method getTorrentMagnetLink execution failed: TypeError: Cannot read property 'x' of undefined"),
	} {
		startErr, st := startFailingSearch(t, raw)

		require.ErrorIs(t, startErr, raw)
		for _, text := range []string{startErr.Error(), st.Message} {
			require.NotContains(t, text, "promise rejected")
			require.NotContains(t, text, "execution failed")
			require.NotContains(t, text, "map[")
			require.Contains(t, text, extensionFailedText)
		}
		require.Empty(t, st.ErrorCode)
	}
}

// No release: the same texts as before, without a code (the TV's "couldn't find this episode"
// card matches "no torrents found" when no code is given).
func TestStartNoTorrentsFoundUnchanged(t *testing.T) {
	startErr, st := startFailingSearch(t, errors.New("no torrents found, please select manually"))

	require.EqualError(t, startErr, "debridstream: Failed to start stream: no torrents found, please select manually")
	require.Equal(t, "Failed to select best torrent, no torrents found, please select manually", st.Message)
	require.Empty(t, st.ErrorCode)
	require.Nil(t, st.Retryable)
	body, err := json.Marshal(httpx.ErrorResponse(startErr))
	require.NoError(t, err)
	require.False(t, strings.Contains(string(body), "errorCode"))
}
