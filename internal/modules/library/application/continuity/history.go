package continuity

import (
	"context"
	"fmt"
	"seanime/internal/database/db_bridge"
	"seanime/internal/releases/localfile"
	"seanime/internal/util"
	"strings"
	"time"
)

const (
	WatchHistoryBucketName = "watch_history"
)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// profiles-hook: the *Ctx variants carry the profile; the others use the
// background context (the profile that owns the playback).

func (m *Manager) GetWatchHistory() WatchHistory {
	return m.GetWatchHistoryCtx(m.background())
}

func (m *Manager) GetWatchHistoryCtx(ctx context.Context) WatchHistory {
	defer util.HandlePanicInModuleThen("continuity/GetWatchHistory", func() {})

	items, err := m.currentStore().All(ctx)
	if err != nil {
		m.logger.Error().Err(err).Msg("continuity: Failed to get watch history")
		return nil
	}

	ret := make(WatchHistory)
	for _, item := range items {
		ret[item.MediaId] = item
	}

	return ret
}

func (m *Manager) GetWatchHistoryItem(mediaId int) *WatchHistoryItemResponse {
	return m.GetWatchHistoryItemCtx(m.background(), mediaId)
}

func (m *Manager) GetWatchHistoryItemCtx(ctx context.Context, mediaId int) *WatchHistoryItemResponse {
	defer util.HandlePanicInModuleThen("continuity/GetWatchHistoryItem", func() {})

	i, found := m.getWatchHistory(ctx, mediaId)
	return &WatchHistoryItemResponse{
		Item:  i,
		Found: found,
	}
}

// UpdateWatchHistoryItem updates the WatchHistoryItem in the file cache.
func (m *Manager) UpdateWatchHistoryItem(opts *UpdateWatchHistoryItemOptions) (err error) {
	return m.UpdateWatchHistoryItemCtx(m.background(), opts)
}

func (m *Manager) UpdateWatchHistoryItemCtx(ctx context.Context, opts *UpdateWatchHistoryItemOptions) (err error) {
	defer util.HandlePanicInModuleWithError("continuity/UpdateWatchHistoryItem", &err)

	// The read-modify-write is serialized by updateMu; the plugin hooks run outside the
	// manager's lock, so a hook may read the history (#222).
	i, added, err := m.updateItem(ctx, func() (*WatchHistoryItem, bool) {
		return m.newOrUpdatedItem(ctx, opts)
	})
	// Garceslab Anime: the profile's position, saved or not (progress_event.go).
	m.publishProgress(ctx, opts)
	if err != nil {
		return fmt.Errorf("continuity: Failed to save watch history item: %w", err)
	}

	_ = m.hookManager().OnWatchHistoryItemUpdated().Trigger(&WatchHistoryItemUpdatedEvent{
		WatchHistoryItem: i,
	})

	// If the item was added, check if we need to remove the oldest item
	if added {
		_ = m.trimWatchHistoryItemsCtx(ctx)
	}

	return nil
}

// updateItem runs build (which reads the current item, with its hook) and saves its result,
// serialized with the other updates and deletes. It returns the saved item and whether it was
// added.
func (m *Manager) updateItem(ctx context.Context, build func() (*WatchHistoryItem, bool)) (*WatchHistoryItem, bool, error) {
	m.updateMu.Lock()
	defer m.updateMu.Unlock()
	i, added := build()
	if err := m.currentStore().Set(ctx, i); err != nil {
		return nil, false, err
	}
	return i, added, nil
}

// newOrUpdatedItem returns the item of opts.MediaId with opts applied, and whether it is new.
func (m *Manager) newOrUpdatedItem(ctx context.Context, opts *UpdateWatchHistoryItemOptions) (*WatchHistoryItem, bool) {
	added := false

	// Get the current history
	i, found := m.getWatchHistory(ctx, opts.MediaId)
	if !found {
		added = true
		i = &WatchHistoryItem{
			Kind:          opts.Kind,
			Filepath:      opts.Filepath,
			MediaId:       opts.MediaId,
			EpisodeNumber: opts.EpisodeNumber,
			CurrentTime:   opts.CurrentTime,
			Duration:      opts.Duration,
			TimeAdded:     time.Now(),
			TimeUpdated:   time.Now(),
		}
	} else {
		i.Kind = opts.Kind
		i.EpisodeNumber = opts.EpisodeNumber
		i.CurrentTime = opts.CurrentTime
		i.Duration = opts.Duration
		i.TimeUpdated = time.Now()
	}
	return i, added
}

func (m *Manager) DeleteWatchHistoryItem(mediaId int) (err error) {
	return m.DeleteWatchHistoryItemCtx(m.background(), mediaId)
}

func (m *Manager) DeleteWatchHistoryItemCtx(ctx context.Context, mediaId int) (err error) {
	defer util.HandlePanicInModuleWithError("continuity/DeleteWatchHistoryItem", &err)

	m.updateMu.Lock()
	defer m.updateMu.Unlock()

	err = m.currentStore().Delete(ctx, mediaId)
	if err != nil {
		return fmt.Errorf("continuity: Failed to delete watch history item: %w", err)
	}

	return nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// GetExternalPlayerEpisodeWatchHistoryItem is called before launching the external player to get the last known position.
// Unlike GetWatchHistoryItem, this checks if the episode numbers match.
func (m *Manager) GetExternalPlayerEpisodeWatchHistoryItem(path string, isStream bool, episode, mediaId int) (ret *WatchHistoryItemResponse) {
	defer util.HandlePanicInModuleThen("continuity/GetExternalPlayerEpisodeWatchHistoryItem", func() {})

	ctx := m.background() // profiles-hook
	if !m.GetSettingsCtx(ctx).WatchContinuityEnabled {
		return &WatchHistoryItemResponse{
			Item:  nil,
			Found: false,
		}
	}

	ret = &WatchHistoryItemResponse{
		Item:  nil,
		Found: false,
	}

	m.logger.Debug().
		Str("path", path).
		Bool("isStream", isStream).
		Int("episode", episode).
		Int("mediaId", mediaId).
		Msg("continuity: Retrieving watch history item")

	// Normalize path
	path = util.NormalizePath(path)

	if isStream {

		event := &WatchHistoryStreamEpisodeItemRequestedEvent{
			WatchHistoryItem: &WatchHistoryItem{},
		}

		m.hookManager().OnWatchHistoryStreamEpisodeItemRequested().Trigger(event)
		if event.DefaultPrevented {
			return &WatchHistoryItemResponse{
				Item:  event.WatchHistoryItem,
				Found: event.WatchHistoryItem != nil,
			}
		}

		if episode == 0 || mediaId == 0 {
			m.logger.Debug().
				Int("episode", episode).
				Int("mediaId", mediaId).
				Msg("continuity: No episode or media provided")
			return
		}

		i, found := m.getWatchHistory(ctx, mediaId)
		if !found || i.EpisodeNumber != episode {
			m.logger.Trace().
				Interface("item", i).
				Msg("continuity: No watch history item found or episode number does not match")
			return
		}

		m.logger.Debug().
			Interface("item", i).
			Msg("continuity: Watch history item found")

		return &WatchHistoryItemResponse{
			Item:  i,
			Found: found,
		}

	} else {
		// Find the local file from the path
		lfs, _, err := db_bridge.GetLocalFiles(m.db)
		if err != nil {
			return ret
		}

		event := &WatchHistoryLocalFileEpisodeItemRequestedEvent{
			Path:             path,
			LocalFiles:       lfs,
			WatchHistoryItem: &WatchHistoryItem{},
		}
		m.hookManager().OnWatchHistoryLocalFileEpisodeItemRequested().Trigger(event)
		if event.DefaultPrevented {
			return &WatchHistoryItemResponse{
				Item:  event.WatchHistoryItem,
				Found: event.WatchHistoryItem != nil,
			}
		}

		var lf *localfile.LocalFile
		// Find the local file from the path
		for _, l := range lfs {
			if l.GetNormalizedPath() == path {
				lf = l
				m.logger.Trace().Msg("continuity: Local file found from path")
				break
			}
		}
		// If the local file is not found, the path might be a filename (in the case of VLC)
		if lf == nil {
			for _, l := range lfs {
				if strings.ToLower(l.Name) == path {
					lf = l
					m.logger.Trace().Msg("continuity: Local file found from filename")
					break
				}
			}
		}

		if lf == nil || lf.MediaId == 0 || !lf.IsMain() {
			m.logger.Trace().Msg("continuity: Local file not found or not main")
			return
		}

		i, found := m.getWatchHistory(ctx, lf.MediaId)
		if !found || i.EpisodeNumber != lf.GetEpisodeNumber() {
			m.logger.Trace().
				Interface("item", i).
				Msg("continuity: No watch history item found or episode number does not match")
			return
		}

		m.logger.Debug().
			Interface("item", i).
			Msg("continuity: Watch history item found")

		return &WatchHistoryItemResponse{
			Item:  i,
			Found: found,
		}
	}
}

func (m *Manager) UpdateExternalPlayerEpisodeWatchHistoryItem(currentTime, duration float64) {
	defer util.HandlePanicInModuleThen("continuity/UpdateWatchHistoryItem", func() {})

	ctx := m.background() // profiles-hook
	if !m.GetSettingsCtx(ctx).WatchContinuityEnabled {
		return
	}

	m.mu.RLock()
	details := m.externalPlayerEpisodeDetails
	m.mu.RUnlock()

	opts, ok := details.Get()
	if !ok {
		return
	}

	// The read-modify-write is serialized by updateMu; the "item requested" hook runs outside
	// the manager's lock (#222).
	_, added, err := m.updateItem(ctx, func() (*WatchHistoryItem, bool) {
		return m.newOrUpdatedExternalItem(ctx, opts, currentTime, duration)
	})
	if err != nil {
		return
	}

	// If the item was added, check if we need to remove the oldest item
	if added {
		_ = m.trimWatchHistoryItemsCtx(ctx)
	}
}

// newOrUpdatedExternalItem returns the external player's item with its new position, and
// whether it is new.
func (m *Manager) newOrUpdatedExternalItem(ctx context.Context, opts *ExternalPlayerEpisodeDetails, currentTime, duration float64) (*WatchHistoryItem, bool) {
	added := false

	// Get the current history
	i, found := m.getWatchHistory(ctx, opts.MediaId)
	if !found {
		added = true
		i = &WatchHistoryItem{
			Kind:          ExternalPlayerKind,
			Filepath:      opts.Filepath,
			MediaId:       opts.MediaId,
			EpisodeNumber: opts.EpisodeNumber,
			CurrentTime:   currentTime,
			Duration:      duration,
			TimeAdded:     time.Now(),
			TimeUpdated:   time.Now(),
		}
	} else {
		i.Kind = ExternalPlayerKind
		i.EpisodeNumber = opts.EpisodeNumber
		i.CurrentTime = currentTime
		i.Duration = duration
		i.TimeUpdated = time.Now()
	}
	return i, added
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (m *Manager) getWatchHistory(ctx context.Context, mediaId int) (ret *WatchHistoryItem, exists bool) {
	defer util.HandlePanicInModuleThen("continuity/getWatchHistory", func() {
		ret = nil
		exists = false
	})

	reqEvent := &WatchHistoryItemRequestedEvent{
		MediaId:          mediaId,
		WatchHistoryItem: ret,
	}
	m.hookManager().OnWatchHistoryItemRequested().Trigger(reqEvent)
	ret = reqEvent.WatchHistoryItem

	if reqEvent.DefaultPrevented {
		return reqEvent.WatchHistoryItem, reqEvent.WatchHistoryItem != nil
	}

	ret, exists, _ = m.currentStore().Get(ctx, mediaId)

	if exists && ret != nil && ret.Duration > 0 {
		// If the item completion ratio is equal or above IgnoreRatioThreshold, don't return anything
		ratio := ret.CurrentTime / ret.Duration
		if ratio >= IgnoreRatioThreshold {
			// keep the timestamp for last-watched sorting
			return nil, false
		}
		if ratio < 0.05 {
			return nil, false
		}
	}

	return
}

// removes the oldest WatchHistoryItem from the store.
func (m *Manager) trimWatchHistoryItems() error {
	return m.trimWatchHistoryItemsCtx(m.background())
}

func (m *Manager) trimWatchHistoryItemsCtx(ctx context.Context) error {
	defer util.HandlePanicInModuleThen("continuity/TrimWatchHistoryItems", func() {})

	if err := m.currentStore().Trim(ctx, MaxWatchHistoryItems); err != nil {
		return fmt.Errorf("continuity: Failed to remove oldest watch history item: %w", err)
	}

	return nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
