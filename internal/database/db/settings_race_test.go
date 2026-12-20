package db_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression test for refactor step S-07 (#111): the HTTP handlers and the background modules
// read the settings while a request saves them. With the old package variable CurrSettings this
// was a data race (this test fails with go test -race on the code before S-07); with the settings
// store it isn't, and every reader gets a whole value.
func TestSettingsConcurrentReadsAndSaves(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertSettings(savedSettings())
	require.NoError(t, err)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				s, err := database.GetSettings()
				if err != nil || s == nil || s.ID != 1 || s.Library == nil {
					t.Errorf("GetSettings = %+v, %v; want the saved settings", s, err)
					return
				}
			}
		}()
	}

	var writers sync.WaitGroup
	for w := 0; w < 2; w++ {
		writers.Add(1)
		go func(w int) {
			defer writers.Done()
			for i := 0; i < 25; i++ {
				next := savedSettings()
				next.Library.AutoPlayNextEpisode = (i+w)%2 == 0
				if _, err := database.UpsertSettings(next); err != nil {
					t.Errorf("UpsertSettings: %v", err)
					return
				}
				if i%5 == 0 {
					forgetCachedSettings(t, database) // the next reader loads the row again
				}
			}
		}(w)
	}
	writers.Wait()
	close(stop)
	wg.Wait()
}
