package profilews

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// #397: each web tab is a client id of its own; the tags of the tabs that are gone (no websocket,
// not tagged for TagIdle) are forgotten, the connected ones and the recent ones are kept.
func TestTagsForgetTheClientsThatAreGone(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var mu sync.Mutex
	connected := []string{"tv-1"}
	tags := NewTagsWith(func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), connected...)
	}, c.Now)

	tags.Tag("tv-1", 1) // connected all along (a long-open websocket tagged once)
	for i := 0; i < 300; i++ {
		tags.Tag(fmt.Sprintf("browser~tab%d", i), 1)
	}
	require.Equal(t, 301, tags.Len())

	c.Advance(TagIdle - time.Minute)
	tags.Tag("browser~recent", 2)
	require.Equal(t, 302, tags.Len(), "nothing is idle long enough yet")

	c.Advance(2 * time.Minute)
	tags.Tag("browser~active", 2)
	require.Equal(t, 303, tags.Len(), "at most one prune an hour (one just ran)")

	c.Advance(tagPruneEvery)
	tags.Tag("browser~active", 2) // the first Tag after the prune interval prunes
	require.Equal(t, 3, tags.Len(), "the gone tabs are forgotten")
	require.Equal(t, int64(1), tags.ProfileOf("tv-1"), "a connected client keeps its tag however old")
	require.Equal(t, int64(2), tags.ProfileOf("browser~recent"))
	require.Equal(t, int64(2), tags.ProfileOf("browser~active"))
	require.Zero(t, tags.ProfileOf("browser~tab0"))

	// The broadcasts of a profile still reach its connected clients.
	require.Equal(t, []string{"tv-1"}, tags.ClientsOf(1, []string{"tv-1", "browser~recent"}))
	require.Equal(t, []string{"browser~recent"}, tags.ClientsOf(2, []string{"tv-1", "browser~recent"}))
}

// Without a websocket manager nothing is pruned (the old behaviour, for tests and tools).
func TestTagsWithoutConnectionsAreNotPruned(t *testing.T) {
	tags := NewTags()
	tags.Tag("a", 1)
	require.Equal(t, 1, tags.Len())
	tags.Untag("a")
	require.Zero(t, tags.Len())
}
