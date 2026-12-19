package debridstream

// From the review of #270 (#272): the order of the link step's defers in start_stream.go was
// untested. This test fails if "defer ready()" stops being the first one (so the last to run).

import (
	"context"
	"errors"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/playback/domain"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// panicLinkProvider panics inside the link step.
type panicLinkProvider struct{ *flowProvider }

func (p *panicLinkProvider) GetTorrentStreamUrl(context.Context, debrid.StreamTorrentOptions, chan debrid.TorrentItem) (string, error) {
	panic("boom in the link step")
}

// #270 review (#272): a panic inside the link step is recovered, moves the start to failed and
// only then answers an awaited start, with the failure. That is the order of the link step's
// defers ("defer ready()" first, so it runs last); swapped, the start would answer nil (not
// failed yet). The panic sends no DirectStreamFailed: the recovered start only calls the
// start-failed hook.
func TestPanicInTheLinkStepAnswersAnAwaitedStartWithAFailure(t *testing.T) {
	a := startAwaited(t, "panic in the link step", "sess-panic", directOpts("pn1"), nil, func(s *flowScenario) {
		s.repo.provider = mo.Some[debrid.Provider](&panicLinkProvider{flowProvider: s.flow})
	})

	err := a.answer(t)
	require.Error(t, err, "an awaited start whose link step panicked answers with a failure")
	assert.Contains(t, err.Error(), "internal error")
	run := a.rec.last()
	require.NotNil(t, run)
	assert.Equal(t, domain.StartFailed, run.state())
	assert.Empty(t, a.failedTo(tvClient), "a panic sends no DirectStreamFailed")
	assert.GreaterOrEqual(t, a.s.failed.Load(), int32(1), "the start-failed hook frees the slot")
	assert.False(t, errors.Is(err, context.Canceled))
}
