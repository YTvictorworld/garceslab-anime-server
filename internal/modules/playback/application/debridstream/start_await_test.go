package debridstream

// A "noneAndAwait" start answers only once its link step ended (#267): on every way out of that
// step, not only when the link came. A start that failed answers with the failure (the viewer
// sessions then release its slot, as for any failed start: #250, #256), one that was cancelled
// or replaced answers nil, as a start cancelled earlier does.

import (
	"context"
	"errors"
	"seanime/internal/events"
	"seanime/internal/hook"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"strings"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// awaitedStart is a "noneAndAwait" start running in the background.
type awaitedStart struct {
	s    *flowScenario
	rec  *runRecorder
	done chan error
}

// startAwaited starts opts (made "noneAndAwait") with viewer session sessionID and the
// start-failed hook, and returns without waiting for its answer.
func startAwaited(t *testing.T, name, sessionID string, opts *StartStreamOptions, setup func(*flowProvider), before func(*flowScenario)) *awaitedStart {
	t.Helper()
	var out strings.Builder
	s := newFlowScenario(t, &out, name, setup)
	s.repo.provider = mo.Some[debrid.Provider](s.flow)
	rec := &runRecorder{}
	s.repo.streamManager.onStartRun = rec.add
	if before != nil {
		before(s)
	}
	opts.PlaybackType = PlaybackTypeNoneAndAwait
	ctx := playback.WithStartFailedHook(context.Background(), func() { s.failed.Add(1) })
	if sessionID != "" {
		ctx = playback.WithViewerSession(ctx, sessionID, func() error { return nil })
	}
	a := &awaitedStart{s: s, rec: rec, done: make(chan error, 1)}
	go func() { a.done <- s.repo.StartStream(ctx, opts) }()
	return a
}

// answer is the start's answer; the test fails if it doesn't come (the request would hang).
func (a *awaitedStart) answer(t *testing.T) error {
	t.Helper()
	select {
	case err := <-a.done:
		return err
	case <-time.After(5 * time.Second):
		run := a.rec.last()
		state := domain.StartState("none")
		if run != nil {
			state = run.state()
		}
		t.Fatalf("the awaited start never answered (its state: %s)", state)
		return nil
	}
}

func (a *awaitedStart) failedTo(client string) []observed {
	var out []observed
	for _, o := range a.s.obs() {
		if o.client == client && o.ev == DirectStreamFailed {
			out = append(out, o)
		}
	}
	return out
}

// checkFails makes a plugin ask for the stream file check, on a link that can't be streamed.
func checkFails(*flowScenario) {
	hook.GlobalHookManager.OnDebridSkipStreamCheck().BindFunc(func(e hook_resolver.Resolver) error {
		ev := e.(*DebridSkipStreamCheckEvent)
		ev.StreamURL = "https://cdn.invalid/archive.zip"
		ev.Retries, ev.RetryDelay = 0, 0
		ev.PreventDefault()
		return e.Next()
	})
}

func TestAwaitedStartAnswersWhenThePluginsFileCheckFails(t *testing.T) {
	t.Run("direct start with a viewer session", func(t *testing.T) {
		a := startAwaited(t, "check fails", "sess-1", directOpts("af1"), nil, checkFails)
		close(a.s.provider.gate("item-af1"))

		err := a.answer(t)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Stream URL is an archive")
		assert.NotContains(t, err.Error(), "https://", "the answer never holds a link")

		run := a.rec.last()
		require.NotNil(t, run)
		assert.Equal(t, []domain.StartState{sAdding, sDown, sLink, sFailed}, statesOf(run))
		// The viewer session the start took is released once, by its id (#256).
		failed := a.failedTo(tvClient)
		require.Len(t, failed, 1)
		assert.Equal(t, "sess-1", failed[0].info.SessionId)
		assert.Contains(t, streamMessages(a.s.ws), "Cannot stream this file: Stream URL is an archive")
	})

	t.Run("relayed start", func(t *testing.T) {
		opts := directOpts("af2")
		opts.ClientId = "" // without a client the start takes the relayed lane
		a := startAwaited(t, "check fails, relayed", "", opts, nil, checkFails)
		close(a.s.provider.gate("item-af2"))

		err := a.answer(t)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Stream URL is an archive")
		// The start-failed hook frees the relayed lane (#250).
		assert.GreaterOrEqual(t, a.s.failed.Load(), int32(1))
		assert.Equal(t, domain.StartFailed, a.rec.last().state())
	})
}

func TestAwaitedStartAnswersWhenCancelledDuringThePluginsFileCheck(t *testing.T) {
	a := startAwaited(t, "cancelled during the check", "sess-2", directOpts("ac1"), nil, func(s *flowScenario) {
		hook.GlobalHookManager.OnDebridSkipStreamCheck().BindFunc(func(e hook_resolver.Resolver) error {
			s.repo.CancelDirectStream(tvClient, nil) // the TV leaves as the check begins
			e.(*DebridSkipStreamCheckEvent).PreventDefault()
			return e.Next()
		})
	})
	close(a.s.provider.gate("item-ac1"))

	require.NoError(t, a.answer(t), "a cancelled start isn't a failure")
	assert.Equal(t, []domain.StartState{sAdding, sDown, sLink, sCancel}, statesOf(a.rec.last()))
	assert.Empty(t, a.failedTo(tvClient))
	assert.Zero(t, a.s.failed.Load())
}

// The other ways out of the link step answer too: a link that never comes is the failure, and a
// plugin that changes the playback type no longer leaves the request waiting.
func TestAwaitedStartAnswersOnEveryWayOut(t *testing.T) {
	t.Run("no link", func(t *testing.T) {
		a := startAwaited(t, "no link", "sess-3", directOpts("an1"), func(p *flowProvider) {
			p.fail["item-an1"] = errors.New("torrent is dead")
		}, nil)
		close(a.s.provider.gate("item-an1"))

		err := a.answer(t)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "torrent is dead")
		failed := a.failedTo(tvClient)
		require.Len(t, failed, 1, "the start's own failure notice only, not a second one")
		assert.Equal(t, "sess-3", failed[0].info.SessionId)
	})

	t.Run("a plugin changes the playback type", func(t *testing.T) {
		a := startAwaited(t, "plugin changes the type", "sess-4", directOpts("ap1"), nil, func(*flowScenario) {
			hook.GlobalHookManager.OnDebridSendStreamToMediaPlayer().BindFunc(func(e hook_resolver.Resolver) error {
				e.(*DebridSendStreamToMediaPlayerEvent).PlaybackType = string(PlaybackTypeNone)
				return e.Next()
			})
		})
		close(a.s.provider.gate("item-ap1"))

		require.NoError(t, a.answer(t))
		assert.Equal(t, domain.StartReady, a.rec.last().state())
		a.s.hides(2)
		for _, e := range a.s.ws.all() {
			if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState {
				assert.NotEqual(t, StreamStatusFailed, st.Status)
			}
		}
	})
}

// The pause after adding the release ends as soon as the start is cancelled or replaced: the
// start stops then, as it did after the pause.
func TestPauseAfterAddingEndsWhenTheStartIsCancelled(t *testing.T) {
	setTestTune(t, func(tu *tunables) { tu.addSettle = time.Hour })
	var out strings.Builder
	s := newFlowScenario(t, &out, "cancelled during the pause after adding", nil)
	added := make(chan struct{})
	s.repo.provider = mo.Some[debrid.Provider](&addHookProvider{flowProvider: s.flow, onAdd: func() { close(added) }})
	rec := &runRecorder{}
	s.repo.streamManager.onStartRun = rec.add

	done := make(chan error, 1)
	go func() { done <- s.repo.StartStream(context.Background(), directOpts("ps1")) }()
	<-added
	s.repo.CancelDirectStream(tvClient, nil)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the start kept pausing after it was cancelled")
	}
	run := rec.last()
	assert.Equal(t, []domain.StartState{sAdding, sCancel}, statesOf(run))
	assert.NotContains(t, s.provider.allCalls(), "GetTorrentStreamUrl id=item-ps1 file=1")
}

// The wait between a plugin's file checks ends as soon as the start is cancelled: the start stops
// then, as it did after the wait.
func TestWaitBetweenFileChecksEndsWhenTheStartIsCancelled(t *testing.T) {
	// The second "Checking stream file..." is sent right before the wait.
	secondCheck := make(chan struct{})
	a := startAwaited(t, "cancelled between two checks", "sess-5", directOpts("rw1"), nil, func(s *flowScenario) {
		checks := 0
		s.ws.onSend = func(e recordedEvent) {
			if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState && st.Message == "Checking stream file..." {
				if checks++; checks == 2 {
					close(secondCheck)
				}
			}
		}
		hook.GlobalHookManager.OnDebridSkipStreamCheck().BindFunc(func(e hook_resolver.Resolver) error {
			ev := e.(*DebridSkipStreamCheckEvent)
			ev.StreamURL = "https://cdn.invalid/archive.zip"
			ev.Retries, ev.RetryDelay = 1, 3600 // an hour before the second check
			ev.PreventDefault()
			return e.Next()
		})
	})
	close(a.s.provider.gate("item-rw1"))
	select {
	case <-secondCheck:
	case <-time.After(5 * time.Second):
		t.Fatal("the second file check never began")
	}
	a.s.repo.CancelDirectStream(tvClient, nil)

	require.NoError(t, a.answer(t), "a cancelled start isn't a failure")
	assert.Equal(t, []domain.StartState{sAdding, sDown, sLink, sCancel}, statesOf(a.rec.last()))
	assert.Empty(t, a.failedTo(tvClient))
}
