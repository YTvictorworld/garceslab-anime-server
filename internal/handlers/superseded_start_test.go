package handlers

import (
	"context"
	"errors"
	"net/http"
	"seanime/internal/events"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/application/viewersessions"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/shared/httpx"
	"testing"

	"github.com/stretchr/testify/require"
)

// #256 (review of #260): start A of a device waits on the release's magnet link (an extension
// call) while the user taps the episode again: start B takes a new session and the stream. When A
// wakes up it is superseded: it must not take B's stream nor touch B's session, whether A then
// fails or would succeed. Real registry and real debrid stream start; only the magnet lookup is
// held by a channel.
func TestSupersededDirectStartLeavesTheNewerStartAlone(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	ana, _ := env.session("Ana", "tv-ana")
	ctx := profiles.WithProfile(context.Background(), ana)

	magnetAsked := make(chan struct{}, 1)
	magnetA := make(chan struct{})
	app := env.app
	svc := viewersessions.New(viewersessions.Ports{
		Viewers: app.ViewerSessions,
		Lane:    func() profiles.PlaybackLane { return app.ProfilesRuntime.Lane },
		Streams: func() playback.Streams { return app.DebridClientRepository },
		ResolveMagnet: func(t *hibiketorrent.AnimeTorrent) (string, error) {
			if t.InfoHash == "hashA" { // A waits for the extension
				magnetAsked <- struct{}{}
				<-magnetA
			}
			return "magnet:?xt=urn:btih:" + t.InfoHash, nil
		},
		Logger: app.Logger,
	})
	start := func(hash string) error {
		return svc.Start(ctx, &playback.StartStreamOptions{
			ClientId: "tv-ana", MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", FileId: "1",
			PlaybackType: playback.PlaybackTypeExternalPlayer,
			Torrent:      &hibiketorrent.AnimeTorrent{Name: "torrent-" + hash, InfoHash: hash},
		}, "LG TV")
	}

	doneA := make(chan error, 1)
	go func() { doneA <- start("hashA") }()
	<-magnetAsked // A is waiting for its magnet link

	require.NoError(t, start("hashB"), "B starts while A waits")
	b, ok := app.ViewerSessions().Get("tv-ana")
	require.True(t, ok)

	provider.fail("item-hashA") // if A got a stream, its link would fail
	close(magnetA)
	errA := <-doneA
	require.Error(t, errA, "A is superseded")
	require.True(t, errors.Is(errA, playback.ErrStartSuperseded), "%v", errA)
	close(provider.gate("item-hashA"))

	got, ok := app.ViewerSessions().Get("tv-ana")
	require.True(t, ok, "B's session stays")
	require.Equal(t, b.ID, got.ID)
	close(provider.gate("item-hashB"))
	waitUntil(t, "B's link", func() bool { return ws.has("tv-ana", events.ExternalPlayerOpenURL, "item-hashB") })
	require.False(t, ws.has("tv-ana", events.ExternalPlayerOpenURL, "item-hashA"))
	require.True(t, app.DebridClientRepository.CancelDirectStreamOf("tv-ana", b.ID, &playback.CancelStreamOptions{}),
		"the device's stream is B's: ending B's session cancels it")
}

// #263: the device's session ends for another reason (here stopped from Settings → Profiles)
// while start A waits on its magnet link. A must say its session ended, not that a newer start
// replaced it, and take no stream.
func TestDirectStartWhoseSessionEndedWhileWaitingSaysSo(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	ana, _ := env.session("Ana", "tv-ana")
	ctx := profiles.WithProfile(context.Background(), ana)

	magnetAsked := make(chan struct{}, 1)
	magnetA := make(chan struct{})
	app := env.app
	svc := viewersessions.New(viewersessions.Ports{
		Viewers: app.ViewerSessions,
		Lane:    func() profiles.PlaybackLane { return app.ProfilesRuntime.Lane },
		Streams: func() playback.Streams { return app.DebridClientRepository },
		ResolveMagnet: func(t *hibiketorrent.AnimeTorrent) (string, error) {
			magnetAsked <- struct{}{}
			<-magnetA
			return "magnet:?xt=urn:btih:" + t.InfoHash, nil
		},
		Logger: app.Logger,
	})

	doneA := make(chan error, 1)
	go func() {
		doneA <- svc.Start(ctx, &playback.StartStreamOptions{
			ClientId: "tv-ana", MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", FileId: "1",
			PlaybackType: playback.PlaybackTypeExternalPlayer,
			Torrent:      &hibiketorrent.AnimeTorrent{Name: "torrent-hashA", InfoHash: "hashA"},
		}, "LG TV")
	}()
	<-magnetAsked // A is waiting for its magnet link

	a, ok := app.ViewerSessions().Get("tv-ana")
	require.True(t, ok, "A took a session")
	_, err := app.ViewerSessions().ReleaseByID(a.ID, sessions.ReasonAdmin)
	require.NoError(t, err)

	close(magnetA)
	errA := <-doneA
	require.ErrorIs(t, errA, playback.ErrStartSessionEnded)
	require.NotErrorIs(t, errA, playback.ErrStartSuperseded, "A was not replaced by a newer start")
	require.Equal(t, http.StatusInternalServerError, httpx.StatusCodeForError(errA), "answered like a superseded start")
	require.Contains(t, errA.Error(), "STREAM_START_SESSION_ENDED")

	_, ok = app.ViewerSessions().Get("tv-ana")
	require.False(t, ok, "no session came back")
	require.Empty(t, app.DebridClientRepository.DirectStreamClientIds(), "A took no stream")
	close(provider.gate("item-hashA"))
	require.False(t, ws.has("tv-ana", events.ExternalPlayerOpenURL, "item-hashA"))
}
