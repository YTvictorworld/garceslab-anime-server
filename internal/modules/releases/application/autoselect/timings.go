package autoselect

// Garceslab Anime: per-step durations of an auto-select, for the one-line timing log of a
// debrid stream start (issue #43, internal/debrid/client/start_timings.go).

import (
	"context"
	releases "seanime/internal/modules/releases/contracts"
	"sync/atomic"
	"time"
)

// StepTimings are the durations of an auto-select's steps (the releases contract).
type StepTimings = releases.StepTimings

type stepTimer struct {
	fileList atomic.Int64
	analyze  atomic.Int64
}

const timerKey contextKey = "autoselect-step-timer"

func withStepTimer(ctx context.Context) (context.Context, *stepTimer) {
	t := &stepTimer{}
	return context.WithValue(ctx, timerKey, t), t
}

func stepTimerFrom(ctx context.Context) *stepTimer {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(timerKey).(*stepTimer)
	return t
}

func (t *stepTimer) addFileList(d time.Duration) {
	if t != nil {
		t.fileList.Add(int64(d))
	}
}

func (t *stepTimer) addAnalyze(d time.Duration) {
	if t != nil {
		t.analyze.Add(int64(d))
	}
}
