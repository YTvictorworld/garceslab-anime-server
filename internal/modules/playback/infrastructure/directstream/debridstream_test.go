package directstream

import (
	"errors"
	"sync/atomic"
	"testing"

	"seanime/internal/events"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/util/result"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// #257: when the player can't load a debrid stream (preStreamError), the start that handed it
// over hears it once, and only for the stream the player is still on: a replaced stream's late
// error notifies nobody.
func TestDebridStreamLoadFailureNotifiesItsStart(t *testing.T) {
	logger := zerolog.Nop()
	m := NewManager(NewManagerOptions{Logger: &logger, WSEventManager: events.NewMockWSEventManager(&logger)})
	base := func() BaseStream {
		return BaseStream{
			manager: m, logger: &logger, clientId: "web",
			subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		}
	}
	newStream := func(failures *atomic.Int32) *DebridStream {
		return &DebridStream{
			httpBaseStream: httpBaseStream{BaseStream: base()},
			streamReadyCh:  make(chan struct{}),
			onFailed:       func() { failures.Add(1) },
		}
	}
	var olderFailures, newerFailures atomic.Int32
	older, newer := newStream(&olderFailures), newStream(&newerFailures)

	m.playbackMu.Lock()
	m.currentStream = mo.Some[Stream](newer) // the newer start replaced the older one
	m.playbackMu.Unlock()

	m.preStreamError(older, errors.New("failed to load content type"))
	require.Zero(t, olderFailures.Load(), "a replaced stream's error frees nothing")
	require.Zero(t, newerFailures.Load())

	m.preStreamError(newer, errors.New("failed to load playback info"))
	require.Equal(t, int32(1), newerFailures.Load(), "the current stream's start hears it")
	newer.notifyStartFailed()
	require.Equal(t, int32(1), newerFailures.Load(), "once")

	// A stream started without a notifier (a plugin, the torrent streams) fails as before.
	plain := &DebridStream{httpBaseStream: httpBaseStream{BaseStream: base()}}
	m.playbackMu.Lock()
	m.currentStream = mo.Some[Stream](plain)
	m.playbackMu.Unlock()
	require.NotPanics(t, func() { m.preStreamError(plain, errors.New("failed to load content type")) })
}
