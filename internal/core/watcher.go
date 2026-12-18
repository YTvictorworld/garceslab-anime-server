package core

import (
	"seanime/internal/events"
	"seanime/internal/util"
	"sync"
)

func (a *App) UpdateLibrarySize(refreshAC bool) {
	if a.Settings == nil || a.Settings.Library == nil {
		return
	}
	paths := a.Settings.Library.GetLibraryPaths()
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
	a.TotalLibrarySize = dirSize

	a.Logger.Info().Msgf("watcher: Library size updated: %s", util.Bytes(dirSize))

	if a.WSEventManager != nil && refreshAC {
		a.WSEventManager.SendEvent(events.RefreshedAnilistAnimeCollection, nil)
	}
}
