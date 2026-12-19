package debridstream

// The owner wants clients (the TV, the web, a plugin) never to learn which debrid service the
// server uses: what a stream start sends them (debrid-stream-state messages, the HTTP answer,
// the file list's error) names no service and holds no link (client_text.go). Fake providers
// that fail the way TorBox does, no debrid service.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// namesTheService matches a debrid service's name or a link in text a client reads.
var namesTheService = regexp.MustCompile(`(?i)torbox|tb-cdn|real-?debrid|all-?debrid|premiumize|debrid-?link|https?://`)

func assertNeutral(t *testing.T, what, text string) {
	t.Helper()
	assert.NotRegexp(t, namesTheService, text, "%s names the debrid service or holds a link", what)
}

// torboxAddError is how TorBox's adapter fails to add a torrent when its API is down.
var torboxAddError = errors.New(`torbox: Failed to add torrent: Post "https://api.torbox.app/v1/api/torrents/createtorrent": EOF`)

type failingAddProvider struct{ *waitProvider }

func (p *failingAddProvider) AddTorrent(debrid.AddTorrentOptions) (string, error) {
	return "", torboxAddError
}

type failingLinkProvider struct{ *waitProvider }

func (p *failingLinkProvider) GetTorrentStreamUrl(context.Context, debrid.StreamTorrentOptions, chan debrid.TorrentItem) (string, error) {
	return "", errors.New(`torbox: Failed to get torrent: Get "https://api.torbox.app/v1/api/torrents/mylist?id=7": EOF`)
}

type failingInfoProvider struct{ *waitProvider }

func (p *failingInfoProvider) GetTorrentInfo(debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	return nil, errors.New("torbox: torrent info timed out after 10s")
}

func neutralStart(hash string, playback StreamPlaybackType) *StartStreamOptions {
	return &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a", PlaybackType: playback,
		Torrent: &hibiketorrent.AnimeTorrent{Name: "Show - 09", InfoHash: hash, MagnetLink: "magnet:?xt=urn:btih:" + hash},
		FileId:  "Show - 09.mkv",
	}
}

// Before: "Failed to add torrent, torbox: Failed to add torrent: Post \"https://api.torbox.app/…\":
// EOF" reached the TV and the HTTP answer. Now neither names the service nor holds a link; the
// error still is the one the provider returned.
func TestClientMessages_AddFailureDoesNotNameTheService(t *testing.T) {
	repo, ws, _ := newSessionTestRepo(t, &failingAddProvider{&waitProvider{}})
	rec := &runRecorder{}
	repo.streamManager.onStartRun = rec.add

	err := repo.StartStream(context.Background(), neutralStart("add", PlaybackTypeExternalPlayer))
	require.Error(t, err)
	assert.ErrorIs(t, err, torboxAddError, "the provider's error is still wrapped")
	assertNeutral(t, "the HTTP answer", err.Error())
	assert.Contains(t, err.Error(), "debrid service: Failed to add torrent")
	assert.Contains(t, streamMessages(ws), `Failed to add torrent, debrid service: Failed to add torrent: Post "(link)": EOF`)
	for _, m := range streamMessages(ws) {
		assertNeutral(t, "a debrid-stream-state message", m)
	}
	// Review of #289: the step reasons go to the server's log, which keeps the service's name
	// (never a token); only what the client reads is neutral.
	steps := rec.last().steps()
	assert.Contains(t, steps[len(steps)-1].Reason, "torbox: Failed to add torrent", "the log keeps the service's name")
	assertNeutral(t, "the failure a client reads", rec.last().failure().Error())
}

// Review of #289: the server's log keeps the service's name; the client's texts don't.
func TestClientMessages_ServerLogKeepsTheServiceName(t *testing.T) {
	repo, ws, _ := newSessionTestRepo(t, &failingLinkProvider{&waitProvider{}})
	logs := captureLogs(repo)

	err := repo.StartStream(context.Background(), neutralStart("log", PlaybackTypeNoneAndAwait))
	require.Error(t, err)
	assertNeutral(t, "the awaited start's answer", err.Error())
	waitForMessage(t, ws, "Failed to get stream URL, debrid service: Failed to get torrent")
	assert.Contains(t, logs.String(), "torbox: Failed to get torrent", "the log names the service")
	assert.NotContains(t, logs.String(), "mylist?id=7", "the log holds no link's path or query (#272)")
}

// A link step that fails: the "Failed to get stream URL" message and an awaited start's answer.
func TestClientMessages_LinkFailureDoesNotNameTheService(t *testing.T) {
	repo, ws, _ := newSessionTestRepo(t, &failingLinkProvider{&waitProvider{}})

	err := repo.StartStream(context.Background(), neutralStart("link", PlaybackTypeNoneAndAwait))
	require.Error(t, err)
	assertNeutral(t, "the awaited start's answer", err.Error())
	assert.Contains(t, err.Error(), "debrid service: Failed to get torrent")
	waitForMessage(t, ws, "Failed to get stream URL, debrid service: Failed to get torrent")
	for _, m := range streamMessages(ws) {
		assertNeutral(t, "a debrid-stream-state message", m)
	}
}

// The status texts of the waits: "Waiting for TorBox to find the release's files…" and
// "Waiting for TorBox to prepare the Spanish release… 37%" became "Waiting for the release's
// files…" and "Downloading the Spanish release… 37%".
func TestClientMessages_WaitsDoNotNameTheService(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
		files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("nia.mkv", 0)}},
		after:        2,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))
	linkPayload(t, ws)
	assert.Contains(t, streamMessages(ws), "Waiting for the release's files…")

	// The Spanish release stays at 5% and stalls: the fallback plays, and the start ends before
	// the test does (its goroutine reads the global hook manager the next test replaces).
	setStall(t, 100*time.Millisecond)
	waitWS := startWaiting(t, &waitProvider{ready: map[string]bool{"varyg": true}}, true)
	linkPayload(t, waitWS)
	assert.Contains(t, streamMessages(waitWS), "Downloading the Spanish release… 5%")

	for _, m := range append(streamMessages(ws), streamMessages(waitWS)...) {
		assertNeutral(t, "a debrid-stream-state message", m)
	}
	assert.Equal(t, "Waiting for the release's files…", pendingFilesMessage())
}

// The file list shown before picking a file (the previews) fails without naming the service.
func TestClientMessages_PreviewsErrorDoesNotNameTheService(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, &failingInfoProvider{&waitProvider{}})

	_, err := repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{
		Torrent: &hibiketorrent.AnimeTorrent{Name: "Show", InfoHash: "pv"},
		Magnet:  "magnet:?xt=urn:btih:pv",
		Media:   &anilist.BaseAnime{},
	})
	require.Error(t, err)
	assertNeutral(t, "the previews' error", err.Error())
	assert.Equal(t, "debrid service: torrent info timed out after 10s", err.Error())
}

// clientError keeps the error chain (errors.Is still finds the start's sentinels) and leaves a
// neutral error as it is.
func TestClientErrorKeepsTheChain(t *testing.T) {
	assert.NoError(t, clientError(nil))
	plain := errors.New("could not find episode 9 in torrent")
	assert.Equal(t, plain.Error(), clientError(plain).Error())
	wrapped := fmt.Errorf("torbox: stalled: %w", &stalledError{reason: "the download stopped"})
	got := clientError(wrapped)
	assert.ErrorIs(t, got, errDownloadStalled)
	assert.Equal(t, "debrid service: stalled: the download stopped", got.Error())
	assert.Equal(t, domain.ClientText(wrapped.Error()), got.Error())
}
