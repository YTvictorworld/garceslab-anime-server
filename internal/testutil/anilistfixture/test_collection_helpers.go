package anilistfixture

import (
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
)

type AnimeCollectionEntryPatch struct {
	Status            *anilist.MediaListStatus
	Progress          *int
	Score             *float64
	Repeat            *int
	AiredEpisodes     *int
	NextAiringEpisode *anilist.BaseAnime_NextAiringEpisode
}

func PatchAnimeCollectionEntry(collection *anilist.AnimeCollection, mediaID int, patch AnimeCollectionEntryPatch) *anilist.AnimeCollection {
	if collection == nil {
		panic("anilist: anime collection is nil")
	}

	entry, currentList := findAnimeCollectionEntry(collection, mediaID)
	if entry == nil {
		panic(fmt.Sprintf("anilist: anime %d not found in collection; use EnsureAnimeCollectionEntry for missing media", mediaID))
	}

	if patch.Status != nil {
		currentList = moveAnimeEntryToStatus(collection, currentList, entry, *patch.Status)
		_ = currentList
	}

	applyAnimeCollectionEntryPatch(entry, patch)
	return collection
}

func EnsureAnimeCollectionEntry(collection *anilist.AnimeCollection, mediaID int, patch AnimeCollectionEntryPatch, client anilist.AnilistClient) *anilist.AnimeCollection {
	if collection == nil {
		panic("anilist: anime collection is nil")
	}
	if _, currentList := findAnimeCollectionEntry(collection, mediaID); currentList != nil {
		return collection
	}
	if client == nil {
		panic(fmt.Sprintf("anilist: cannot add anime %d without a client", mediaID))
	}
	if patch.Status == nil {
		panic(fmt.Sprintf("anilist: cannot add anime %d without a status", mediaID))
	}

	baseAnime, err := client.BaseAnimeByID(context.Background(), &mediaID)
	if err != nil {
		panic(err)
	}

	entry := &anilist.AnimeCollection_MediaListCollection_Lists_Entries{
		Media: baseAnime.GetMedia(),
	}
	list := ensureAnimeStatusList(collection, *patch.Status)
	list.Entries = append(list.Entries, entry)

	return PatchAnimeCollectionEntry(collection, mediaID, patch)
}

func PatchAnimeCollectionWithRelationsEntry(collection *anilist.AnimeCollectionWithRelations, mediaID int, patch AnimeCollectionEntryPatch) *anilist.AnimeCollectionWithRelations {
	if collection == nil {
		panic("anilist: anime collection with relations is nil")
	}

	entry, currentList := findAnimeCollectionWithRelationsEntry(collection, mediaID)
	if entry == nil {
		panic(fmt.Sprintf("anilist: anime %d not found in relation collection; use EnsureAnimeCollectionWithRelationsEntry for missing media", mediaID))
	}

	if patch.Status != nil {
		currentList = moveAnimeRelationsEntryToStatus(collection, currentList, entry, *patch.Status)
		_ = currentList
	}

	applyAnimeCollectionWithRelationsEntryPatch(entry, patch)
	return collection
}

func EnsureAnimeCollectionWithRelationsEntry(collection *anilist.AnimeCollectionWithRelations, mediaID int, patch AnimeCollectionEntryPatch, client anilist.AnilistClient) *anilist.AnimeCollectionWithRelations {
	if collection == nil {
		panic("anilist: anime collection with relations is nil")
	}
	if _, currentList := findAnimeCollectionWithRelationsEntry(collection, mediaID); currentList != nil {
		return collection
	}
	if client == nil {
		panic(fmt.Sprintf("anilist: cannot add anime %d without a client", mediaID))
	}
	if patch.Status == nil {
		panic(fmt.Sprintf("anilist: cannot add anime %d without a status", mediaID))
	}

	completeAnime, err := client.CompleteAnimeByID(context.Background(), &mediaID)
	if err != nil {
		panic(err)
	}

	entry := &anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{
		Media: completeAnime.GetMedia(),
	}
	list := ensureAnimeRelationsStatusList(collection, *patch.Status)
	list.Entries = append(list.Entries, entry)

	return PatchAnimeCollectionWithRelationsEntry(collection, mediaID, patch)
}

func applyAnimeCollectionEntryPatch(entry *anilist.AnimeCollection_MediaListCollection_Lists_Entries, patch AnimeCollectionEntryPatch) {
	if patch.Status != nil {
		entry.Status = patch.Status
	}
	if patch.Progress != nil {
		entry.Progress = patch.Progress
	}
	if patch.Score != nil {
		entry.Score = patch.Score
	}
	if patch.Repeat != nil {
		entry.Repeat = patch.Repeat
	}
	if patch.AiredEpisodes != nil {
		entry.Media.Episodes = patch.AiredEpisodes
	}
	if patch.NextAiringEpisode != nil {
		entry.Media.NextAiringEpisode = patch.NextAiringEpisode
	}
}

func applyAnimeCollectionWithRelationsEntryPatch(entry *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries, patch AnimeCollectionEntryPatch) {
	if patch.Status != nil {
		entry.Status = patch.Status
	}
	if patch.Progress != nil {
		entry.Progress = patch.Progress
	}
	if patch.Score != nil {
		entry.Score = patch.Score
	}
	if patch.Repeat != nil {
		entry.Repeat = patch.Repeat
	}
	if patch.AiredEpisodes != nil {
		entry.Media.Episodes = patch.AiredEpisodes
	}
}

func findAnimeCollectionEntry(collection *anilist.AnimeCollection, mediaID int) (*anilist.AnimeCollection_MediaListCollection_Lists_Entries, *anilist.AnimeCollection_MediaListCollection_Lists) {
	if collection == nil || collection.MediaListCollection == nil {
		return nil, nil
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list == nil || list.Entries == nil {
			continue
		}
		for _, entry := range list.Entries {
			if entry != nil && entry.GetMedia().GetID() == mediaID {
				return entry, list
			}
		}
	}

	return nil, nil
}

func findAnimeCollectionWithRelationsEntry(collection *anilist.AnimeCollectionWithRelations, mediaID int) (*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries, *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists) {
	if collection == nil || collection.MediaListCollection == nil {
		return nil, nil
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list == nil || list.Entries == nil {
			continue
		}
		for _, entry := range list.Entries {
			if entry != nil && entry.GetMedia().GetID() == mediaID {
				return entry, list
			}
		}
	}

	return nil, nil
}

func moveAnimeEntryToStatus(collection *anilist.AnimeCollection, currentList *anilist.AnimeCollection_MediaListCollection_Lists, entry *anilist.AnimeCollection_MediaListCollection_Lists_Entries, status anilist.MediaListStatus) *anilist.AnimeCollection_MediaListCollection_Lists {
	if currentList != nil && currentList.Status != nil && *currentList.Status == status {
		return currentList
	}
	if currentList != nil {
		removeAnimeEntry(currentList, entry.GetMedia().GetID())
	}

	target := ensureAnimeStatusList(collection, status)
	target.Entries = append(target.Entries, entry)
	return target
}

func moveAnimeRelationsEntryToStatus(collection *anilist.AnimeCollectionWithRelations, currentList *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists, entry *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries, status anilist.MediaListStatus) *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists {
	if currentList != nil && currentList.Status != nil && *currentList.Status == status {
		return currentList
	}
	if currentList != nil {
		removeAnimeRelationsEntry(currentList, entry.GetMedia().GetID())
	}

	target := ensureAnimeRelationsStatusList(collection, status)
	target.Entries = append(target.Entries, entry)
	return target
}

func ensureAnimeStatusList(collection *anilist.AnimeCollection, status anilist.MediaListStatus) *anilist.AnimeCollection_MediaListCollection_Lists {
	if collection.MediaListCollection == nil {
		collection.MediaListCollection = &anilist.AnimeCollection_MediaListCollection{}
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list != nil && list.Status != nil && *list.Status == status {
			if list.Entries == nil {
				list.Entries = []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{}
			}
			return list
		}
	}

	name := string(status)
	isCustomList := false
	list := &anilist.AnimeCollection_MediaListCollection_Lists{
		Status:       testPointer(status),
		Name:         &name,
		IsCustomList: &isCustomList,
		Entries:      []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{},
	}
	collection.MediaListCollection.Lists = append(collection.MediaListCollection.Lists, list)
	return list
}

func ensureAnimeRelationsStatusList(collection *anilist.AnimeCollectionWithRelations, status anilist.MediaListStatus) *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists {
	if collection.MediaListCollection == nil {
		collection.MediaListCollection = &anilist.AnimeCollectionWithRelations_MediaListCollection{}
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list != nil && list.Status != nil && *list.Status == status {
			if list.Entries == nil {
				list.Entries = []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{}
			}
			return list
		}
	}

	name := string(status)
	isCustomList := false
	list := &anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{
		Status:       testPointer(status),
		Name:         &name,
		IsCustomList: &isCustomList,
		Entries:      []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{},
	}
	collection.MediaListCollection.Lists = append(collection.MediaListCollection.Lists, list)
	return list
}

func removeAnimeEntry(list *anilist.AnimeCollection_MediaListCollection_Lists, mediaID int) {
	for idx, entry := range list.GetEntries() {
		if entry != nil && entry.GetMedia().GetID() == mediaID {
			list.Entries = append(list.Entries[:idx], list.Entries[idx+1:]...)
			return
		}
	}
}

func removeAnimeRelationsEntry(list *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists, mediaID int) {
	for idx, entry := range list.GetEntries() {
		if entry != nil && entry.GetMedia().GetID() == mediaID {
			list.Entries = append(list.Entries[:idx], list.Entries[idx+1:]...)
			return
		}
	}
}

func testPointer[T any](value T) *T {
	return &value
}
