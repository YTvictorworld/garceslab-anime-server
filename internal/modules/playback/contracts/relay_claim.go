package playback

import "context"

// The server's relay (the direct stream manager) plays one stream at a time, guarded by the
// relayed playback lane. A browser's start (#100) holds a viewer session, and takes the lane
// only when it plays the file directly through the relay: the viewer sessions put the way to
// take it in the start's context.

type relayClaimKey struct{}

// WithRelayClaim returns ctx with the way a browser's start takes the relay's lane: claim takes
// it (an error: another device holds it), and the release it returns frees it again if this
// start still holds it (the start failed or didn't play directly).
func WithRelayClaim(ctx context.Context, claim func() (release func(), err error)) context.Context {
	if claim == nil {
		return ctx
	}
	return context.WithValue(ctx, relayClaimKey{}, claim)
}

// RelayClaim returns the claim WithRelayClaim set (nil: none, so nothing guards the relay but
// its own state).
func RelayClaim(ctx context.Context) func() (func(), error) {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(relayClaimKey{}).(func() (func(), error))
	return f
}
