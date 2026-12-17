package handlers

import (
	"seanime/internal/database/models"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The first setup (HandleGettingStarted) turns on the chosen debrid provider in a goroutine while
// the modules refresh reads the debrid settings. It used to change the cached settings value in
// place, which every reader shares: a data race (#201, refactor step S-13). It now saves a changed
// copy. This test fails with go test -race on the old code.
func TestEnableDebridFromGettingStartedDoesNotChangeTheSharedSettings(t *testing.T) {
	logger := util.NewLogger()
	database := testutil.NewTestEnv(t).MustNewDatabase(logger)
	before := &models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Provider: "", StreamPreferredResolution: "1080"}
	_, err := database.UpsertDebridSettings(before)
	require.NoError(t, err)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				s, found := database.GetDebridSettings()
				if !found || s.StreamPreferredResolution != "1080" {
					t.Errorf("GetDebridSettings = %+v, %v", s, found)
					return
				}
				_ = s.Enabled && s.Provider != "" && s.ApiKey != "" && s.IncludeDebridStreamInLibrary
			}
		}()
	}
	enableDebridFromGettingStarted(database, "torbox", "test-key")
	close(stop)
	wg.Wait()

	got, found := database.GetDebridSettings()
	require.True(t, found)
	assert.True(t, got.Enabled)
	assert.Equal(t, "torbox", got.Provider)
	assert.Equal(t, "test-key", got.ApiKey)
	assert.True(t, got.IncludeDebridStreamInLibrary)
	assert.Equal(t, "1080", got.StreamPreferredResolution, "the other fields are kept")
	assert.Equal(t, uint(1), got.ID)
}
