package core

import (
	"seanime/internal/events"
	"seanime/internal/util"
	"sync"
)

// UpdateLibrarySize computes the size of the library folders and stores it (LibrarySize). It
// runs in a goroutine at startup and on every settings save, while requests read the size.
func (a *App) UpdateLibrarySize(refreshAC bool) {
	settings := a.Settings()
	if settings == nil || settings.Library == nil {
		return
	}
	paths := settings.Library.GetLibraryPaths()
	if len(paths) == 0 {
		return
	}

	var dirSize uint64 = 0
	mu := sync.Mutex{}
	wg := sync.WaitGroup{}
	for _, path := range paths {
		if path == "" {
			continue
		}
		wg.Add(1)
		go func(path string) {
			defer wg.Done()
			ds, _ := util.DirSize(path)
			mu.Lock()
			dirSize += ds
			mu.Unlock()
		}(path)
	}
	wg.Wait()
	a.totalLibrarySize.Store(dirSize)

	a.Logger.Info().Msgf("watcher: Library size updated: %s", util.Bytes(dirSize))

	if a.WSEventManager != nil && refreshAC {
		a.WSEventManager.SendEvent(events.RefreshedAnilistAnimeCollection, nil)
	}
}

// LibrarySize is the size of the library folders in bytes, as last computed by
// UpdateLibrarySize (0 until then). Safe to call while it is being updated.
func (a *App) LibrarySize() uint64 {
	return a.totalLibrarySize.Load()
}
