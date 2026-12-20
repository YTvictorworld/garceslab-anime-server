package db_test

import (
	"seanime/internal/database/models"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression test for #201 (refactor step S-13): HTTP handlers and the dummy provider read the
// debrid settings while a request saves them. With the old package variables
// CurrentDebridSettings and CurrentDummyDebridSettings this was a data race (this test fails with
// go test -race on the code before S-13); with the settings stores it isn't.
func TestDebridSettingsConcurrentReadsAndSaves(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)
	_, err := database.UpsertDebridSettings(savedDebridSettings())
	require.NoError(t, err)
	_, err = database.UpsertDummyDebridSettings(&models.DummyDebridSettings{Enabled: true})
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
				s, found := database.GetDebridSettings()
				if !found || s == nil || s.ID != 1 {
					t.Errorf("GetDebridSettings = %+v, %v; want the saved settings", s, found)
					return
				}
				d, found := database.GetDummyDebridSettings()
				if !found || d == nil || d.ID != 1 {
					t.Errorf("GetDummyDebridSettings = %+v, %v; want the saved settings", d, found)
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
				next := savedDebridSettings()
				next.StreamAutoSelect = (i+w)%2 == 0
				if _, err := database.UpsertDebridSettings(next); err != nil {
					t.Errorf("UpsertDebridSettings: %v", err)
					return
				}
				if _, err := database.UpsertDummyDebridSettings(&models.DummyDebridSettings{Enabled: true, ReadyDelayMs: i}); err != nil {
					t.Errorf("UpsertDummyDebridSettings: %v", err)
					return
				}
			}
		}(w)
	}
	writers.Wait()
	close(stop)
	wg.Wait()
}
