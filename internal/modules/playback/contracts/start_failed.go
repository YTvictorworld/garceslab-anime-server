package playback

import "context"

// startFailedKey is the context key of a start's failure hook.
type startFailedKey struct{}

// WithStartFailedHook returns ctx with a hook that StartStream calls when the start fails after it
// has already returned (the debrid link never came, the file can't be streamed, the player
// couldn't open it). A failure before StartStream returns is its error instead (a "noneAndAwait"
// start that fails while it waits for the link does both, #267). The viewer
// sessions use it to free the relayed playback lane a failed start took. The hook may be called
// from another goroutine and more than once.
func WithStartFailedHook(ctx context.Context, f func()) context.Context {
	if f == nil {
		return ctx
	}
	return context.WithValue(ctx, startFailedKey{}, f)
}

// StartFailedHook returns the hook WithStartFailedHook set (nil: none).
func StartFailedHook(ctx context.Context) func() {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(startFailedKey{}).(func())
	return f
}
