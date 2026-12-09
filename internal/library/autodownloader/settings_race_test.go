package autodownloader

import (
	"seanime/internal/database/models"
	"seanime/internal/util"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestSettingsCanBeSavedWhileTheLoopRuns saves the settings several times in a row while the
// loop started by Start is running, as saving the settings page does (#109). Under -race it
// fails if the loop reads the settings without the lock; it also fails if a save blocks the
// loop (a save sending on a channel while holding the lock the loop needs).
func TestSettingsCanBeSavedWhileTheLoopRuns(t *testing.T) {
	logger := util.NewLogger()
	ad := New(&NewAutoDownloaderOptions{
		Logger:       logger,
		IsOfflineRef: util.NewRef(true), // a run stops right away: this test is about the settings
	})

	go ad.start()

	// Each save applies its settings from its own goroutine, so two saves in a row can land in
	// any order (unchanged by #109): wait for each one before the next, while the previous
	// save may still be notifying the loop.
	for i := range 6 {
		interval := 15 + i
		ad.SetSettings(&models.AutoDownloaderSettings{Enabled: i%2 == 0, Interval: interval})
		require.Eventually(t, func() bool {
			s := ad.GetSettings()
			return s != nil && s.Interval == interval
		}, 5*time.Second, time.Millisecond)
	}

	// The loop takes every notification: none stays stuck in a channel (with a save waiting on
	// the lock the loop needs, they would stay full).
	require.Eventually(t, func() bool {
		return len(ad.settingsUpdatedCh) == 0 && len(ad.startCh) == 0 && len(ad.stopCh) == 0
	}, 5*time.Second, 5*time.Millisecond)
}
