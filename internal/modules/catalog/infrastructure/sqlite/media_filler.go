package sqlite

import (
	"github.com/goccy/go-json"
	"github.com/samber/mo"
	"seanime/internal/api/filler"
	catalog "seanime/internal/modules/catalog/contracts"
	"slices"
	"time"
)

// MediaFillerItem is a media's filler episodes (catalog.MediaFillerItem).
type MediaFillerItem = catalog.MediaFillerItem

// copyMediaFillerItem returns a copy of the item that shares nothing with it.
func copyMediaFillerItem(item *MediaFillerItem) *MediaFillerItem {
	c := *item
	c.FillerEpisodes = slices.Clone(item.FillerEpisodes)
	return &c
}

// GetCachedMediaFillers will return all the media fillers (cache-first).
// If the cache is empty, it will fetch the media fillers from the database.
// The map and its items belong to the caller: the cache holds its own values, which nothing
// changes after they are cached, so the caller may change what it gets.
func (db *Store) GetCachedMediaFillers() (map[int]*MediaFillerItem, error) {

	cached, err := db.loadMediaFillers()
	if err != nil {
		return nil, err
	}

	res := make(map[int]*MediaFillerItem, len(cached))
	for id, item := range cached {
		res[id] = copyMediaFillerItem(item)
	}
	return res, nil
}

// loadMediaFillers returns the cached media fillers, loading them first if the cache is empty.
// The map and its items are shared: callers must not change them.
func (db *Store) loadMediaFillers() (map[int]*MediaFillerItem, error) {

	db.mediaFillersMu.Lock()
	defer db.mediaFillersMu.Unlock()
	if db.mediaFillers.IsPresent() {
		return db.mediaFillers.MustGet(), nil
	}

	var res []*MediaFiller
	err := db.gormdb.Find(&res).Error
	if err != nil {
		return nil, err
	}

	// Unmarshal the media fillers
	mediaFillers := make(map[int]*MediaFillerItem)
	for _, mf := range res {

		var fillerData filler.Data
		if err := json.Unmarshal(mf.Data, &fillerData); err != nil {
			return nil, err
		}

		// Get the filler episodes
		var fillerEpisodes []string
		if fillerData.FillerEpisodes != nil || len(fillerData.FillerEpisodes) > 0 {
			fillerEpisodes = fillerData.FillerEpisodes
		}

		mediaFillers[mf.MediaID] = &MediaFillerItem{
			DbId:           mf.ID,
			Provider:       mf.Provider,
			MediaId:        mf.MediaID,
			Slug:           mf.Slug,
			LastFetchedAt:  mf.LastFetchedAt,
			FillerEpisodes: fillerEpisodes,
		}
	}

	// Cache the media fillers
	db.mediaFillers = mo.Some(mediaFillers)

	return mediaFillers, nil
}

func (db *Store) GetMediaFillerItem(mediaId int) (*MediaFillerItem, bool) {

	mediaFillers, err := db.loadMediaFillers()
	if err != nil {
		return nil, false
	}

	item, ok := mediaFillers[mediaId]
	if !ok {
		return nil, false
	}

	return copyMediaFillerItem(item), true
}

func (db *Store) InsertMediaFiller(
	provider string,
	mediaId int,
	slug string,
	lastFetchedAt time.Time,
	fillerEpisodes []string,
) error {

	// Marshal the filler data
	fillerData := filler.Data{
		FillerEpisodes: fillerEpisodes,
	}

	fillerDataBytes, err := json.Marshal(fillerData)
	if err != nil {
		return err
	}

	// Delete the existing media filler
	_ = db.DeleteMediaFiller(mediaId)

	// Save the media filler
	err = db.gormdb.Create(&MediaFiller{
		Provider:      provider,
		MediaID:       mediaId,
		Slug:          slug,
		LastFetchedAt: lastFetchedAt,
		Data:          fillerDataBytes,
	}).Error
	if err != nil {
		return err
	}

	// Update the cache
	db.forgetCachedMediaFillers()

	return nil
}

// SaveMediaFillerItems saves the filler episodes and the last fetch time of the given items
// (found by their DbId) in the database. Items without filler episodes are skipped. The caller
// keeps its items: the cache is emptied, not edited.
func (db *Store) SaveMediaFillerItems(items []*MediaFillerItem) error {

	for _, mf := range items {
		if mf == nil || len(mf.FillerEpisodes) == 0 {
			continue
		}
		// Marshal the filler data
		fillerData := filler.Data{
			FillerEpisodes: mf.FillerEpisodes,
		}

		fillerDataBytes, err := json.Marshal(fillerData)
		if err != nil {
			return err
		}

		// Save the media filler
		err = db.gormdb.Model(&MediaFiller{}).
			Where("id = ?", mf.DbId).
			Updates(map[string]interface{}{
				"last_fetched_at": mf.LastFetchedAt,
				"data":            fillerDataBytes,
			}).Error
		if err != nil {
			return err
		}
	}

	// Update the cache
	db.forgetCachedMediaFillers()

	return nil
}

func (db *Store) DeleteMediaFiller(mediaId int) error {

	mediaFillers, err := db.loadMediaFillers()
	if err != nil {
		return err
	}

	item, ok := mediaFillers[mediaId]
	if !ok {
		return nil
	}

	err = db.gormdb.Delete(&MediaFiller{}, item.DbId).Error
	if err != nil {
		return err
	}

	// Update the cache
	db.forgetCachedMediaFillers()

	return nil
}

// forgetCachedMediaFillers empties the cache of the media fillers: the next read loads them again.
func (db *Store) forgetCachedMediaFillers() {
	db.mediaFillersMu.Lock()
	db.mediaFillers = mo.None[map[int]*MediaFillerItem]()
	db.mediaFillersMu.Unlock()
}
