package core

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// #325: Cleanup runs the cleanup functions last added first, like defer. NewApp adds the closing
// of profiles.db before the modules (initModulesOnce) add theirs, so the modules stop before the
// database they write to closes.
func TestCleanupRunsLastAddedFirst(t *testing.T) {
	app := &App{}
	var order []string
	app.AddCleanupFunction(func() { order = append(order, "close profiles.db") })
	app.AddCleanupFunction(func() { order = append(order, "wait for the profiles runtime") })
	app.AddCleanupFunction(func() { order = append(order, "close the playback module") })

	app.Cleanup()

	require.Equal(t, []string{
		"close the playback module",
		"wait for the profiles runtime",
		"close profiles.db",
	}, order)
}

// A cleanup function can be added while Cleanup runs (a module can add one late, e.g. the
// torrent streaming settings add theirs the first time they load; since #331 only then, not on
// every save): neither races, and the one added late is left for a later Cleanup.
func TestCleanupFunctionsCanBeAddedWhileCleanupRuns(t *testing.T) {
	app := &App{}
	added := make(chan struct{})
	release := make(chan struct{})
	app.AddCleanupFunction(func() {
		close(added)
		<-release
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		app.Cleanup()
	}()
	<-added
	ranLate := false
	app.AddCleanupFunction(func() { ranLate = true })
	close(release)
	wg.Wait()
	require.False(t, ranLate, "a function added during Cleanup is not run by it")
	require.Len(t, app.Cleanups, 2)
}
