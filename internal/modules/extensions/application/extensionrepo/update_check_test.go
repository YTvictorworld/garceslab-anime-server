package extension_repo

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The background update check (started by NewRepository, after the first load of the external
// extensions) writes the update data while the extension routes read it (GetAllExtensions,
// GetUpdateData). Regression test for the data race between them (found by the extension routes'
// characterization test, S-18b): run with -race. A second load reads the first-load signal while
// the check starts.
func TestUpdateCheckDoesNotRaceWithReaders(t *testing.T) {
	repo, _ := newExternalExtensionTestRepository(t)

	// Before the check, the update data is the empty list; the check of an empty bank leaves nil.
	repo.ReloadExternalExtensions()
	require.Eventually(t, func() bool {
		_ = repo.GetAllExtensions(false)
		return repo.GetUpdateData() == nil
	}, 10*time.Second, time.Millisecond, "the update check never ran")
	repo.ReloadExternalExtensions()
	require.Nil(t, repo.GetAllExtensions(false).HasUpdate)
}

// Close stops the background update check, which otherwise runs for the life of the process
// (one goroutine per repository).

// Close stops the background update check, which otherwise runs for the life of the process
// (one goroutine per repository), both while it waits for the first load and between checks.
func TestCloseStopsTheUpdateCheck(t *testing.T) {
	repo, _ := newExternalExtensionTestRepository(t)
	repo.Close()
	select {
	case <-repo.updateCheckDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the update check didn't stop before the first load")
	}

	repo2, _ := newExternalExtensionTestRepository(t)
	repo2.ReloadExternalExtensions()
	require.Eventually(t, func() bool { return repo2.GetUpdateData() == nil }, 10*time.Second, time.Millisecond)
	repo2.Close()
	repo2.Close() // twice is fine
	select {
	case <-repo2.updateCheckDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the update check didn't stop while it waited for the next check")
	}
}
