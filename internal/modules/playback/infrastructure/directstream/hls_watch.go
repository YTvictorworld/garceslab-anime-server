package directstream

import (
	"fmt"
	anime "seanime/internal/library/entries"
	"seanime/internal/player"
)

// A browser's repackaged stream (#100, step 10): the server's converter makes HLS segments for
// one playback session, and the browser plays them; nothing goes through this manager's single
// relayed stream. These helpers drive the browser's player for it without touching the stream
// another device may be playing through the relay.

// ActiveClient returns the client whose stream the relay serves or prepares ("", false: none).
func (m *Manager) ActiveClient() (string, bool) {
	m.playbackMu.Lock()
	defer m.playbackMu.Unlock()
	if cs, ok := m.currentStream.Get(); ok {
		return cs.ClientId(), true
	}
	if m.preparingClientID != "" && !m.preparationCanceled {
		return m.preparingClientID, true
	}
	return "", false
}

// ShowOpening opens the client's player in its loading state, without stopping the relayed
// stream.
func (m *Manager) ShowOpening(clientID, step string) {
	if m.mediacoreCoordinator != nil {
		m.mediacoreCoordinator.OpenAndAwait(player.TargetVideoCore, clientID, step)
	}
}

// AbortOpening closes the client's loading player with the reason, without stopping the relayed
// stream.
func (m *Manager) AbortOpening(clientID string, err error) {
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	m.abortOpen(clientID, reason, PlaybackTargetVideoCore)
}

// WatchHLS hands the client's player the session's playlist.
func (m *Manager) WatchHLS(opts WatchHLSOptions) error {
	episodeCollection, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{
		HookManager:         m.hookManager,
		Media:               opts.Media,
		MetadataProviderRef: m.metadataProviderRef,
		Logger:              m.Logger,
	})
	if err != nil {
		return fmt.Errorf("could not list the episodes: %w", err)
	}
	episode, ok := episodeCollection.FindEpisodeByAniDB(opts.AnidbEpisode)
	if !ok {
		return fmt.Errorf("could not find episode %s", opts.AnidbEpisode)
	}
	var entryListData *anime.EntryListData
	if opts.Media != nil {
		if collection, ok := m.animeCollection.Get(); ok {
			if entry, ok := collection.GetListEntryFromAnimeId(opts.Media.ID); ok {
				entryListData = anime.NewEntryListData(entry)
			}
		}
	}
	url := "{{SERVER_URL}}" + opts.PlayURL
	info := &player.PlaybackInfo{
		ID:            opts.SessionID,
		Target:        player.TargetVideoCore,
		PlaybackType:  player.PlaybackTypeDebrid,
		PlaybackURI:   url,
		StreamURL:     url,
		MimeType:      "application/vnd.apple.mpegurl",
		MkvMetadata:   opts.Metadata,
		Media:         opts.Media,
		Episode:       episode,
		EntryListData: entryListData,
		StreamType:    "hls",
	}
	if m.mediacoreCoordinator != nil {
		m.mediacoreCoordinator.Watch(player.TargetVideoCore, opts.ClientID, info)
	}
	return nil
}
