package updater

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdater_GetLatestUpdateShouldFallback(t *testing.T) {
	fixture := newUpdaterTestFixture(t)
	websiteUrl = fixture.deadAPIURL

	u := fixture.newUpdater("2.0.2", nil)
	// update channel is "github"

	update, err := u.GetLatestUpdate()
	require.NoError(t, err)
	require.NotNilf(t, update, "update should contain the latest release")
	assert.Equal(t, fixture.release.TagName, update.Release.TagName)
	assert.Equal(t, MajorRelease, update.Type)
}

func TestUpdater_GetLatestUpdateSeanime(t *testing.T) {
	fixture := newUpdaterTestFixture(t)

	u := fixture.newUpdater("2.0.2", nil)
	u.SetUpdateChannel("seanime")

	update, err := u.GetLatestUpdate()
	require.NoError(t, err)
	require.NotNilf(t, update, "update should contain the latest release")
	assert.Equal(t, fixture.release.TagName, update.Release.TagName)
	assert.Equal(t, MajorRelease, update.Type)
}

func TestUpdater_GetLatestUpdate(t *testing.T) {
	fixture := newUpdaterTestFixture(t)
	u := fixture.newUpdater(fixture.release.Version, nil)
	u.SetUpdateChannel("seanime")

	update, err := u.GetLatestUpdate()
	require.NoError(t, err)
	require.Nil(t, update)
}

// Regression test for #331: a settings save replaces the update channel and turns the update
// check on or off (InitOrRefreshModules) while the update check reads them. With -race this test
// reported GetLatestUpdate reading UpdateChannel and checkForUpdate while they were written.
func TestUpdater_ChannelChangedWhileCheckingForUpdates(t *testing.T) {
	fixture := newUpdaterTestFixture(t)
	u := fixture.newUpdater("2.0.2", nil)

	done := make(chan struct{})
	go func() { // what every settings save does
		defer close(done)
		for i := range 50 {
			u.SetEnabled(true)
			if i%2 == 0 {
				u.SetUpdateChannel("seanime")
			} else {
				u.SetUpdateChannel("github")
			}
		}
	}()
	for range 50 {
		_, err := u.GetLatestUpdate()
		require.NoError(t, err)
	}
	<-done
	assert.Contains(t, []string{"seanime", "github"}, u.UpdateChannel())
}
