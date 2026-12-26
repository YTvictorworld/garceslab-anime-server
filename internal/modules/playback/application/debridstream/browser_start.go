package debridstream

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/playback/domain"
)

// A browser's start (#100, step 10): once the link is ready the start chooses how the file plays
// on the device (the "choosing_path" state), then plays it directly or through a playback
// session that repackages it.

// browserStartContext is what the start's request context carries for the choice: the link step
// runs on a context of its own, so it is read before.
type browserStartContext struct {
	relayClaim      func() (func(), error)
	viewerSessionID string
}

// playInBrowser runs the choice. It reports direct=true when the browser plays the file as it is
// (the caller hands it to the relay), and an error once the start failed (the browser's player is
// closed with the reason, the start is marked failed).
//
// When it plays directly, releaseRelay frees the relay's lane the start took (call it if the
// relay then fails to load the file); it is a no-op otherwise.
func (s *StreamManager) playInBrowser(ctx context.Context, bs browserStartContext, run *startRun, opts *StartStreamOptions, link string, media *anilist.BaseAnime) (direct bool, releaseRelay func(), err error) {
	releaseRelay = func() {}
	sessions := s.repository.browserSessions
	player, ok := s.repository.directStreamManager.(BrowserPlayer)
	if sessions == nil || !ok {
		err := errors.New("this server can't choose how to play in the browser")
		run.move(domain.StartFailed, err.Error())
		s.abortPlayer(opts, err)
		return false, releaseRelay, err
	}
	player.ShowOpening(opts.ClientId, "Choosing how to play it on this device...")

	profile := domain.ClientProfile{Preset: domain.PresetBrowser}
	if opts.ClientProfile != nil {
		profile = *opts.ClientProfile
	}
	// The relay plays one stream at a time: the start may play directly only once it holds the
	// relay's lane (taken atomically, so two starts can't both get it, and a later start through
	// the relay is refused instead of replacing this one), and while the relay serves no other
	// device. Otherwise the file is repackaged.
	allowDirect := false
	if claim := bs.relayClaim; claim != nil {
		if release, err := claim(); err == nil {
			releaseRelay, allowDirect = release, true
		}
	} else {
		allowDirect = true // no lane to take (no profiles): the relay's own state decides
	}
	if active, busy := player.ActiveClient(); busy && active != opts.ClientId {
		allowDirect = false
	}
	choice, err := sessions.Choose(ctx, BrowserChoice{
		ClientID:        opts.ClientId,
		ViewerSessionID: bs.viewerSessionID,
		Link:            link,
		Profile:         profile,
		Quality:         opts.Quality,
		Network:         opts.Network,
		AllowDirect:     allowDirect,
	})
	if err != nil {
		releaseRelay()
		run.move(domain.StartFailed, err.Error())
		player.AbortOpening(opts.ClientId, err)
		return false, func() {}, err
	}
	if choice.Direct {
		run.move(domain.StartReady, "the device plays the file as it is")
		s.repository.directStreamManager.BeginOpen(opts.ClientId, "Loading...", func() {
			s.repository.CancelStreamFor(opts.ClientId, &CancelStreamOptions{RemoveTorrent: false})
		})
		return true, releaseRelay, nil
	}
	releaseRelay() // repackaged: the relay isn't used
	if err := player.WatchHLS(WatchHLSOptions{
		ClientID: opts.ClientId, SessionID: choice.SessionID, PlayURL: choice.PlayURL,
		Media: media, AnidbEpisode: opts.AniDBEpisode, Metadata: choice.Metadata,
	}); err != nil {
		sessions.End(choice.SessionID, opts.ClientId)
		run.move(domain.StartFailed, "the player couldn't be given the stream: "+err.Error())
		player.AbortOpening(opts.ClientId, err)
		return false, func() {}, err
	}
	run.move(domain.StartReady, choice.Reason)
	return false, func() {}, nil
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
