package events

import (
	"testing"

	"github.com/rs/zerolog"
)

// A new app's event manager replaced the global event sender while the AniList cache's
// background checks of an app created earlier sent toasts through it (the mobile server started
// again in the same process, the tests that build several servers). It was a plain package
// variable: the mobile route tests reported "DATA RACE" under -race (#348). Run with -race: the
// read below is never ordered with the write, so the race detector sees any unsynchronized
// access on every run.
func TestGlobalEventSenderIsSafeWhileANewManagerIsCreated(t *testing.T) {
	logger := zerolog.Nop()
	prev := GlobalWSEventManager()
	t.Cleanup(func() { SetGlobalWSEventManager(prev) })

	created := make(chan *WSEventManager)
	go func() { created <- NewWSEventManager(&logger) }()
	GlobalWSEventManager().SendEvent(InfoToast, "back online") // an earlier app's health check
	m := <-created

	if got := GlobalWSEventManager(); got == nil || got.WSEventManager != m {
		t.Fatalf("the global event sender is %v, want the new manager's", got)
	}
}

// Before the first manager the global sender is nil, and sending through it does nothing.
func TestGlobalEventSenderNilDoesNothing(t *testing.T) {
	prev := GlobalWSEventManager()
	t.Cleanup(func() { SetGlobalWSEventManager(prev) })
	SetGlobalWSEventManager(nil)

	GlobalWSEventManager().SendEvent(InfoToast, "nothing")
	GlobalWSEventManager().SendEventTo("client", InfoToast, "nothing")
	if ids := GlobalWSEventManager().GetClientIds(); ids != nil {
		t.Fatalf("GetClientIds on nil = %v, want nil", ids)
	}
}
