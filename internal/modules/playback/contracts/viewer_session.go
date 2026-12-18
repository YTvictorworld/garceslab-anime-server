package playback

import "context"

// viewerSessionKey is the context key of the viewer session a direct start took.
type viewerSessionKey struct{}

// WithViewerSession returns ctx with the id of the viewer session (the profiles module's
// registry) that a direct start took. StartStream records it on the client's direct stream, so
// the end of a session cancels only the stream started for it, and a failure of that stream
// ends only that session, never a newer start's on the same device (#256).
func WithViewerSession(ctx context.Context, sessionID string) context.Context {
	if sessionID == "" {
		return ctx
	}
	return context.WithValue(ctx, viewerSessionKey{}, sessionID)
}

// ViewerSessionID returns the id WithViewerSession set ("": none).
func ViewerSessionID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(viewerSessionKey{}).(string)
	return id
}
