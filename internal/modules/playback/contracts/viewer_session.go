package playback

import (
	"context"
	"errors"
)

// ErrStartSuperseded is a direct start that a newer start of the same device replaced while it
// was still preparing (its viewer session is no longer the device's): it stops without taking
// the stream or touching the newer start's session (#256).
var ErrStartSuperseded = errors.New("STREAM_START_SUPERSEDED: a newer start on this device replaced this one")

// ErrStartSessionEnded is a direct start whose viewer session ended for another reason while it
// was still preparing (idle, disconnected past the grace, stopped from Settings, the profile
// started watching on another device, the profile was deleted): the device has no session any
// more, so it stops without taking the stream, like a superseded start (#263).
var ErrStartSessionEnded = errors.New("STREAM_START_SESSION_ENDED: this device's viewing session ended before the start finished")

// viewerSessionKey is the context key of the viewer session a direct start took.
type viewerSessionKey struct{}

type viewerSession struct {
	id      string
	current func() error
}

// WithViewerSession returns ctx with the id of the viewer session (the profiles module's
// registry) that a direct start took, and current, which reports whether that session is still
// the device's: nil if it is, ErrStartSuperseded if a newer start replaced it, ErrStartSessionEnded
// if it ended for another reason (#263). StartStream checks current when it takes the client's
// stream, under the lock that guards the streams, and fails with its error; it records the id on
// the stream, so the end of a session cancels only the stream started for it, and a failure of
// that stream ends only that session (#256). current may be nil (no check).
func WithViewerSession(ctx context.Context, sessionID string, current func() error) context.Context {
	if sessionID == "" {
		return ctx
	}
	return context.WithValue(ctx, viewerSessionKey{}, viewerSession{id: sessionID, current: current})
}

// ViewerSessionID returns the id WithViewerSession set ("": none).
func ViewerSessionID(ctx context.Context) string {
	return viewerSessionFrom(ctx).id
}

// ViewerSessionCurrent returns the check WithViewerSession set (nil: none).
func ViewerSessionCurrent(ctx context.Context) func() error {
	return viewerSessionFrom(ctx).current
}

func viewerSessionFrom(ctx context.Context) viewerSession {
	if ctx == nil {
		return viewerSession{}
	}
	v, _ := ctx.Value(viewerSessionKey{}).(viewerSession)
	return v
}
