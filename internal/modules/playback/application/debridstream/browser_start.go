package debridstream

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
)

// A browser's start (#100, step 10): once the link is ready the start chooses how the file plays
// on the device (the "choosing_path" state), then plays it directly or through a playback
// session that repackages it.

// playInBrowser runs the choice. It reports direct=true when the browser plays the file as it is
// (the caller hands it to the relay), and an error once the start failed (the browser's player is
// closed with the reason, the start is marked failed).
func (s *StreamManager) playInBrowser(ctx context.Context, run *startRun, opts *StartStreamOptions, link string, media *anilist.BaseAnime) (direct bool, err error) {
	sessions := s.repository.browserSessions
	player, ok := s.repository.directStreamManager.(BrowserPlayer)
	if sessions == nil || !ok {
		err := errors.New("this server can't choose how to play in the browser")
		run.move(domain.StartFailed, err.Error())
		s.abortPlayer(opts, err)
		return false, err
	}
	player.ShowOpening(opts.ClientId, "Choosing how to play it on this device...")

	profile := domain.ClientProfile{Preset: domain.PresetBrowser}
	if opts.ClientProfile != nil {
		profile = *opts.ClientProfile
	}
	// The relay plays one stream at a time: while it serves another device, this one gets the
	// file repackaged instead.
	active, busy := player.ActiveClient()
	choice, err := sessions.Choose(ctx, BrowserChoice{
		ClientID:        opts.ClientId,
		ViewerSessionID: playback.ViewerSessionID(ctx),
		Link:            link,
		Profile:         profile,
		Quality:         opts.Quality,
		Network:         opts.Network,
		AllowDirect:     !busy || active == opts.ClientId,
	})
	if err != nil {
		run.move(domain.StartFailed, err.Error())
		player.AbortOpening(opts.ClientId, err)
		return false, err
	}
	if choice.Direct {
		run.move(domain.StartReady, "the device plays the file as it is")
		s.repository.directStreamManager.BeginOpen(opts.ClientId, "Loading...", func() {
			s.repository.CancelStreamFor(opts.ClientId, &CancelStreamOptions{RemoveTorrent: false})
		})
		return true, nil
	}
	if err := player.WatchHLS(WatchHLSOptions{
		ClientID: opts.ClientId, SessionID: choice.SessionID, PlayURL: choice.PlayURL,
		Media: media, AnidbEpisode: opts.AniDBEpisode, Metadata: choice.Metadata,
	}); err != nil {
		sessions.End(choice.SessionID, opts.ClientId)
		run.move(domain.StartFailed, "the player couldn't be given the stream: "+err.Error())
		player.AbortOpening(opts.ClientId, err)
		return false, err
	}
	run.move(domain.StartReady, choice.Reason)
	return false, nil
}

// abortPlayer closes the start's player with the reason (the native player's, or the browser's
// without touching the relayed stream).
func (s *StreamManager) abortPlayer(opts *StartStreamOptions, err error) {
	switch opts.PlaybackType {
	case PlaybackTypeNativePlayer:
		s.repository.directStreamManager.AbortOpen(opts.ClientId, err)
	case PlaybackTypeBrowser:
		if player, ok := s.repository.directStreamManager.(BrowserPlayer); ok {
			player.AbortOpening(opts.ClientId, err)
		}
	}
}

// updatePlayerStep shows the start's step on its player's loading screen.
func (s *StreamManager) updatePlayerStep(opts *StartStreamOptions, step string) {
	switch opts.PlaybackType {
	case PlaybackTypeNativePlayer:
		s.repository.directStreamManager.UpdateOpenStep(opts.ClientId, step)
	case PlaybackTypeBrowser:
		if player, ok := s.repository.directStreamManager.(BrowserPlayer); ok {
			player.ShowOpening(opts.ClientId, step)
		}
	}
}
