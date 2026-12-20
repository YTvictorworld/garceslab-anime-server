package updater

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression test for #334: the cached latest release and the "already checked" flag were plain
// fields. The update check (GetLatestRelease) wrote them while the releases cron job and the
// "check for updates" route reset the flag (ShouldRefetchReleases), from other goroutines. With
// -race this test reported those writes and reads.
func TestUpdater_RefetchRequestedWhileCheckingForUpdates(t *testing.T) {
	fixture := newUpdaterTestFixture(t)
	u := fixture.newUpdater("2.0.2", nil)

	var wg sync.WaitGroup
	wg.Go(func() { // the releases cron job and HandleCheckForUpdates
		for range 50 {
			u.ShouldRefetchReleases()
		}
	})
	wg.Go(func() { // HandleGetLatestUpdate
		for range 25 {
			_, err := u.GetLatestUpdate()
			assert.NoError(t, err)
		}
	})
	for range 25 {
		release, err := u.GetLatestRelease("github")
		require.NoError(t, err)
		require.NotNil(t, release)
		assert.Equal(t, fixture.release.TagName, release.TagName)
	}
	wg.Wait()
}
