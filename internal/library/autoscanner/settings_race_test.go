package autoscanner

import (
	"seanime/internal/database/models"
	"seanime/internal/events"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestSettingsCanBeSavedWhileTheScannerRuns saves the library settings while the scanner started
// by Start and a scan read them, as saving the settings page does (#109). Under -race it fails
// if either reads the settings without the lock.
func TestSettingsCanBeSavedWhileTheScannerRuns(t *testing.T) {
	h := newAutoScannerTestWrapper(t, true, 5*time.Millisecond)
	h.seedSettings(t, "")

	saved := make(chan struct{})
	go func() {
		defer close(saved)
		h.autoScanner.SetSettings(models.LibrarySettings{AutoScan: true, ScannerMatchingThreshold: 0.5})
	}()
	h.autoScanner.Start()
	h.autoScanner.RunNow() // a scan reads the matching settings
	<-saved

	// A file change goes through the goroutine started by Start, so its read of the settings
	// has happened by the time this scan completes.
	h.autoScanner.Notify()
	require.Eventually(t, func() bool {
		return h.wsEventManager.count(events.AutoScanCompleted) == 2
	}, 5*time.Second, 5*time.Millisecond)
	require.True(t, h.autoScanner.IsEnabled())
}
