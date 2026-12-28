package debridstream

// Starting a debrid stream (refactor step S-15 (a) split it out of stream.go): choose the release
// and file (auto-select or the user's choice), add it to the debrid service, wait for the link
// and hand it to the client (direct play) or the server's player.

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/database/db_bridge"
	"seanime/internal/events"
	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	profiles "seanime/internal/modules/profiles/contracts"
	releases "seanime/internal/modules/releases/contracts"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/shared/logging"
	"seanime/internal/shared/parking"
	"seanime/internal/util"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// desktopMediaPlayersFeature is the name in the error of PlaybackTypeDefault: the desktop media
// players are parked (internal/parked/mediaplayers).
const desktopMediaPlayersFeature = "Desktop media players"

// Reasons of the start's steps that several places give (start_run.go).
const (
	playerClosedReason = "the player was closed"
	cancelledReason    = "the stream was cancelled or replaced"
)

// startStream is called by the client to start streaming a torrent
func (s *StreamManager) startStream(ctx context.Context, opts *StartStreamOptions) (err error) {
	// S-15 (e): the start's steps, as the state machine of plan §4.6 bis (start_run.go). A start
	// that returns an error (a panic included) without saying why below failed for that error.
	run := s.newStartRun()
	defer func() {
		if err != nil {
			// #272: what the caller shows (an HTTP answer, a plugin's promise) never holds a
			// provider's link or token (the providers redact their errors already), nor the
			// debrid service's name. The start's reason keeps the name (it goes to the log;
			// failure() makes it neutral for an awaited start's answer).
			err = logging.RedactServiceError(err)
			run.move(domain.StartFailed, err.Error())
			err = clientError(err)
		}
	}()
	defer util.HandlePanicInModuleWithError("debrid/client/StartStream", &err)

	// Garceslab Anime (#250): who hears that the start failed after this function returned (the
	// viewer sessions free the relayed playback lane it took). A failure before is err.
	onFailed := playback.StartFailedHook(ctx)
	failedLate := func() {
		if onFailed != nil {
			onFailed()
		}
	}

	s.repository.logger.Info().
		Str("clientId", opts.ClientId).
		Any("playbackType", opts.PlaybackType).
		Int("mediaId", opts.MediaId).Msgf("debridstream: Starting stream for episode %s", opts.AniDBEpisode)

	provider, err := s.repository.GetProvider()
	if err != nil {
		return fmt.Errorf("debridstream: Failed to start stream: %w", err)
	}
	// The start's waits (domain/startpolicy.go) and its ports on the provider (ports.go).
	policy := s.repository.tune.startPolicy()
	ports := s.repository.startPortsFor(provider)

	// Garceslab Anime: take the slot of this stream (cancels only the streams it replaces), named
	// after the viewer session a direct start took (#256).
	// A start that a newer one of the same device replaced while it was preparing stops here
	// (ErrStartSuperseded, or ErrStartSessionEnded if its session ended for another reason: #263),
	// without taking the newer start's stream. Only a start that got its slot records its options
	// as the previous ones (in takeSlotFor, #263).
	// linkStepStarted: the link step (the goroutine below) runs and owns how the start ends.
	linkStepStarted := false
	slot, err := s.takeSlotFor(opts, playback.ViewerSessionID(ctx), playback.ViewerSessionCurrent(ctx))
	if err != nil {
		run.move(domain.StartCancelled, refusedReason(err))
		return err
	}
	ws := s.eventsFor(slot)
	if slot.isDirect {
		ctx = releases.WithStatusClient(ctx, slot.clientId)
	}
	defer func() {
		// Once the link step started, it tells the viewer sessions how the start ended (#267: an
		// awaited start that failed there returns its failure too).
		if err != nil && !linkStepStarted {
			s.notifyDirect(slot, DirectStreamFailed)
		}
	}()

	// Garceslab Anime: per-step durations, one INFO line per start (start_timings.go). The
	// link step logs it when the stream URL arrives; an earlier failure logs it here.
	timings := newStartTimings(opts.MediaId, opts.EpisodeNumber)
	defer func() {
		switch {
		case linkStepStarted: // the link step logs its own
		case err != nil:
			timings.log(s.repository.logger, "failed")
		default:
			timings.log(s.repository.logger, "cancelled") // replaced or closed before the add
		}
	}()

	ws.SendEvent(events.ShowIndefiniteLoader, "debridstream")
	//defer func() {
	//	ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
	//}()

	if opts.PlaybackType == PlaybackTypeNativePlayer {
		s.repository.directStreamManager.BeginOpen(opts.ClientId, "Selecting torrent...", func() {
			s.repository.CancelStream(&CancelStreamOptions{RemoveTorrent: true})
		})
	}
	if opts.PlaybackType == PlaybackTypeBrowser {
		// The browser's player opens in its loading state; the relayed stream another device may
		// be playing is left alone (#100).
		s.updatePlayerStep(opts, "Selecting torrent...")
	}

	//
	// Get the media info
	//
	media, _, err := s.getMediaInfo(ctx, opts.MediaId)
	if err != nil {
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return err
	}
	if opts.PlaybackType == PlaybackTypeNativePlayer && !s.repository.directStreamManager.IsOpenActive(opts.ClientId) {
		run.move(domain.StartCancelled, playerClosedReason)
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return nil
	}
	if slot.isDirect {
		slot.mu.Lock()
		slot.mediaTitle = media.GetPreferredTitle()
		slot.mu.Unlock()
		s.notifyDirect(slot, DirectStreamResolving)
	}
	// Garceslab Anime: the subtitle translation warms its model up meanwhile (stream_events.go).
	profileID := profiles.IDFromContext(ctx)
	s.repository.publishStream(playback.StreamResolvingTopic, playback.StreamEvent{
		ClientID: opts.ClientId, ProfileID: profileID, MediaID: opts.MediaId, Episode: opts.EpisodeNumber,
	})

	episodeNumber := opts.EpisodeNumber
	aniDbEpisode := strconv.Itoa(episodeNumber)
	// #100: a "start again" of the episode the browser plays keeps its release and file.
	if s.reuseRelease(opts) {
		s.repository.logger.Debug().Str("client", opts.ClientId).Msg("debridstream: Starting the playing release again")
	}

	selectedTorrent := opts.Torrent
	fileId := opts.FileId
	filepath := ""
	var fallback *playbackTorrent // Garceslab Anime (#54): started if the waited-for release isn't ready in time
	waitLanguage := ""
	// Garceslab Anime: the file is chosen after adding the release (pending_files.go).
	pendingFiles := false
	var pendingFileIndex *int

	if opts.AutoSelect {

		ws.SendEvent(events.DebridStreamState, StreamState{
			Status:      StreamStatusDownloading,
			TorrentName: "-",
			Message:     "Selecting best torrent...",
		})

		// Garceslab Anime: the subtitle-aware step's progress on this client's loading screen.
		onProgress := func(detail string) {
			s.updatePlayerStep(opts, detail)
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusDownloading,
				TorrentName: "-",
				Message:     detail,
			})
		}
		findBest := s.findBest
		if findBest == nil {
			findBest = s.repository.findBestTorrent
		}
		// Garceslab Anime (#76): the release prepared ahead for this profile's episode, else the search.
		// #100: the auto-select ranks the releases by how they play on this device.
		pt, err := s.findOrTakePrepared(withDeviceProfile(ctx, opts.ClientProfile), findBest, provider, opts.MediaId, media, opts.EpisodeNumber, onProgress)
		if err != nil {
			shown := clientError(err) // #272, no service name: shown to the client
			s.abortPlayer(opts, shown)
			// Garceslab Anime: a rate-limited search says so, with its code; the HTTP answer
			// carries the client text too, never the extension's raw error.
			ws.SendEvent(events.DebridStreamState, failedState("-", "Failed to select best torrent", shown))
			ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
			return startError("debridstream: Failed to start stream", shown)
		}
		selectedTorrent = pt.torrent
		fileId = pt.fileId
		filepath = pt.filepath
		timings.setSteps(pt.timings)
		fallback, waitLanguage = pt.fallback, pt.waitLanguage
		pendingFiles = pt.pendingFiles
	} else {
		// Manual selection
		if selectedTorrent == nil {
			ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
			return fmt.Errorf("debridstream: Failed to start stream, no torrent provided")
		}

		ws.SendEvent(events.DebridStreamState, StreamState{
			Status:      StreamStatusDownloading,
			TorrentName: selectedTorrent.Name,
			Message:     "Analyzing selected torrent...",
		})

		// If no fileId is provided, we need to analyze the torrent to find the correct file
		if fileId == "" {
			var chosenFileIndex *int
			if opts.FileIndex != nil {
				chosenFileIndex = opts.FileIndex
			}
			manualStart := time.Now()
			pt, err := s.repository.findBestTorrentFromManualSelection(provider, selectedTorrent, media, opts.EpisodeNumber, chosenFileIndex)
			timings.setManual(time.Since(manualStart))
			if err != nil {
				shown := clientError(err) // #272, no service name: shown to the client
				s.abortPlayer(opts, shown)
				ws.SendEvent(events.DebridStreamState, failedState(selectedTorrent.Name, "Failed to analyze torrent", shown))
				ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
				return startError("debridstream: Failed to analyze torrent", shown)
			}
			selectedTorrent = pt.torrent
			fileId = pt.fileId
			filepath = pt.filepath
			pendingFiles, pendingFileIndex = pt.pendingFiles, pt.fileIndex
		}
	}

	if selectedTorrent == nil {
		s.abortPlayer(opts, fmt.Errorf("debridstream: Failed to start stream, no torrent provided"))
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return fmt.Errorf("debridstream: Failed to start stream, no torrent provided")
	}
	if opts.PlaybackType == PlaybackTypeNativePlayer && !s.repository.directStreamManager.IsOpenActive(opts.ClientId) {
		run.move(domain.StartCancelled, playerClosedReason)
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return nil
	}

	run.move(domain.StartAdding, "adding the release to the debrid service")
	ws.SendEvent(events.DebridStreamState, StreamState{
		Status:      StreamStatusDownloading,
		TorrentName: selectedTorrent.Name,
		Message:     "Adding torrent...",
	})

	// Add the torrent to the debrid service
	addStart := time.Now()
	torrentItemId, err := provider.AddTorrent(debrid.AddTorrentOptions{
		MagnetLink:   selectedTorrent.MagnetLink,
		InfoHash:     selectedTorrent.InfoHash,
		SelectFileId: fileId, // RD-only, download only the selected file
	})
	timings.setAdd(time.Since(addStart))
	if err != nil {
		ws.SendEvent(events.DebridStreamState, StreamState{
			Status:      StreamStatusFailed,
			TorrentName: selectedTorrent.Name,
			Message:     fmt.Sprintf("Failed to add torrent, %v", clientError(err)), // #272, no service name
		})
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return fmt.Errorf("debridstream: Failed to add torrent: %w", err)
	}

	// The pause ends early if the start is cancelled or replaced meanwhile: begin then says so.
	settle := time.NewTimer(policy.AddSettle)
	select {
	case <-settle.C:
	case <-slot.done():
		settle.Stop()
	}

	// What the request's context carries for a browser's choice (#100); the link step below runs
	// on its own context.
	browserStart := browserStartContext{relayClaim: playback.RelayClaim(ctx), viewerSessionID: playback.ViewerSessionID(ctx)}

	// Save the current torrent item id
	ctx, cancelCtx := context.WithCancel(context.Background())
	if !slot.begin(torrentItemId, cancelCtx) {
		// Replaced or cancelled while the torrent was being added
		run.move(domain.StartCancelled, "replaced or cancelled while the release was added")
		cancelCtx()
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		return nil
	}

	// The answer of a "noneAndAwait" start: the link step closes readyCh once, at the latest when
	// it ends, whichever way it ends (#267), with awaitErr set if the start failed.
	readyCh := make(chan struct{})
	var awaitErr error
	readyOnce := sync.Once{}
	ready := func() {
		readyOnce.Do(func() {
			awaitErr = run.failure()
			close(readyCh)
		})
	}

	// Launch a goroutine that will listen to the added torrent's status
	linkStepStarted = true
	go func(ctx context.Context) {
		// First, so it runs last: after a panic was recovered and moved the start to failed.
		defer ready()
		defer util.HandlePanicInModuleThen("debrid/client/StartStream", func() {
			run.move(domain.StartFailed, "the start stopped on an internal error")
			failedLate()
		})
		defer func() {
			ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		}()

		defer func() {
			// Cancel the context
			slot.cancelDownload()
		}()

		s.repository.logger.Debug().Msg("debridstream: Listening to torrent status")

		// Garceslab Anime (#54): the fallback below may change which release
		// streams; the goroutine works on its own copies.
		selectedTorrent, fileId, filepath := selectedTorrent, fileId, filepath

		// Garceslab Anime (#54): an uncached release picked for the profile's
		// subtitle language is waited for within a limit (language_wait.go).
		var wait *languageWait
		linkCtx := ctx
		if fallback != nil {
			wait = newLanguageWait(ctx, policy.LanguageWaitLimit, policy.LanguageStall)
			defer wait.stop()
			linkCtx = wait.ctx
		}
		serviceName := providerName(provider.GetSettings().ID) // logs only: clients never read it
		var waiting atomic.Bool
		waiting.Store(wait != nil)

		startMessage := "Downloading torrent..."
		if wait != nil {
			startMessage = waitingMessage(waitLanguage, 0)
		}
		run.move(domain.StartDownloading, "the service is preparing the release")
		ws.SendEvent(events.DebridStreamState, StreamState{
			Status:      StreamStatusDownloading,
			TorrentName: selectedTorrent.Name,
			Message:     startMessage,
		})

		itemCh := make(chan debrid.TorrentItem, 1)

		go func() {
			for item := range itemCh {
				run.report(item.CompletionPercentage)
				step := fmt.Sprintf("Awaiting stream: %d%%", item.CompletionPercentage)
				message := fmt.Sprintf("Downloading torrent: %d%%", item.CompletionPercentage)
				if waiting.Load() {
					wait.progress(item.CompletionPercentage)
					step = waitingMessage(waitLanguage, item.CompletionPercentage)
					message = step
				}
				if opts.PlaybackType == PlaybackTypeNativePlayer {
					if !s.repository.directStreamManager.UpdateOpenStep(opts.ClientId, step) {
						return
					}
				}
				if opts.PlaybackType == PlaybackTypeBrowser {
					s.updatePlayerStep(opts, step)
				}

				ws.SendEvent(events.DebridStreamState, StreamState{
					Status:      StreamStatusDownloading,
					TorrentName: item.Name,
					Message:     message,
				})
			}
		}()

		// Await the stream URL
		// For Torbox, this will wait until the entire torrent is downloaded
		linkStart := time.Now()
		var streamUrl string
		var err error
		if pendingFiles {
			// Garceslab Anime: the release is in the account now; choose its file as soon
			// as the service has its metadata (pending_files.go). Fetching the metadata
			// isn't a stalled download, so the language wait only counts its time limit.
			if wait != nil {
				wait.pauseStall(true)
			}
			run.move(domain.StartChoosingFile, "waiting for the service to list the release's files")
			msg := pendingFilesMessage()
			s.updatePlayerStep(opts, msg)
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusDownloading,
				TorrentName: selectedTorrent.Name,
				Message:     msg,
			})
			// The download's progress on each read, as for the link step ("Downloading… 37%").
			onFilesProgress := func(p domain.DownloadSnapshot) {
				progress := downloadingMessage(p.Percent())
				if wait != nil {
					progress = waitingMessage(waitLanguage, p.Percent())
				}
				s.updatePlayerStep(opts, progress)
				ws.SendEvent(events.DebridStreamState, StreamState{
					Status:      StreamStatusDownloading,
					TorrentName: selectedTorrent.Name,
					Message:     progress,
				})
			}
			fileId, filepath, err = s.repository.resolvePendingFile(linkCtx, policy, ports, torrentItemId, selectedTorrent, media, episodeNumber, pendingFileIndex, onFilesProgress)
			if wait != nil {
				wait.pauseStall(false)
			}
			if errors.Is(err, errDownloadStalled) {
				// The download stopped making progress (pending_files.go): the start gave up
				// on it; a waited-for language release then falls back to another one below.
				run.move(domain.StartStalled, err.Error())
			}
		}
		if err == nil {
			reason := "asking the service for the link"
			if pendingFiles {
				reason = "the episode's file was chosen; asking the service for the link"
			}
			run.move(domain.StartWaitingLink, reason)
			streamUrl, err = ports.links.StreamLink(linkCtx, torrentItemId, fileId, itemCh)
		}
		if wait != nil {
			wait.stop()
			waiting.Store(false)
			if err != nil && ctx.Err() == nil {
				// Not ready in time (or the service failed): start the best
				// instantly available release instead (language_wait.go).
				selectedTorrent, fileId, filepath, streamUrl, err = s.startFallback(ctx, fallbackStart{
					ws: ws, slot: slot, run: run, provider: provider, links: ports.links, opts: opts, wait: wait, itemCh: itemCh,
					serviceName: serviceName, waitLanguage: waitLanguage, fallback: fallback,
					selected: selectedTorrent, fileId: fileId, filepath: filepath, streamUrl: streamUrl, err: err,
				})
			}
		}
		timings.setLink(time.Since(linkStart))
		// #272: the failure goes to the log, the start's reason (an awaited start's answer) and
		// the client's "Failed to get stream URL" message: never with a provider's link or token.
		// The log and the reason keep the debrid service's name; what the client reads doesn't
		// (clientError below, failure()).
		err = logging.RedactServiceError(err)
		switch {
		case ctx.Err() != nil:
			timings.log(s.repository.logger, "cancelled")
		case err != nil:
			timings.log(s.repository.logger, "failed")
		default:
			timings.log(s.repository.logger, "ok")
		}

		go func() {
			close(itemCh)
		}()

		if ctx.Err() != nil {
			run.move(domain.StartCancelled, cancelledReason)
			s.repository.logger.Debug().Msg("debridstream: Context cancelled, stopping stream")
			return
		}
		if opts.PlaybackType == PlaybackTypeNativePlayer && !s.repository.directStreamManager.IsOpenActive(opts.ClientId) {
			run.move(domain.StartCancelled, playerClosedReason)
			return
		}

		if err != nil {
			s.repository.logger.Err(err).Msg("debridstream: Failed to get stream URL")
			switch {
			case errors.Is(err, context.Canceled):
				run.move(domain.StartCancelled, cancelledReason)
			case errors.Is(err, errDownloadStalled):
				run.move(domain.StartFailed, err.Error()) // stalled, then failed
			default:
				run.move(domain.StartFailed, "no link: "+err.Error())
			}
			if !errors.Is(err, context.Canceled) {
				s.notifyDirect(slot, DirectStreamFailed)
				failedLate()
				shown := clientError(err)
				message := fmt.Sprintf("Failed to get stream URL, %v", shown)
				if errors.Is(err, errDownloadStalled) {
					message = stalledMessage(shown)
				}
				ws.SendEvent(events.DebridStreamState, StreamState{
					Status:      StreamStatusFailed,
					TorrentName: selectedTorrent.Name,
					Message:     message,
				})
			}
			return
		}

		skipCheckEvent := &DebridSkipStreamCheckEvent{
			StreamURL:  streamUrl,
			Retries:    4,
			RetryDelay: 8,
		}
		_ = s.repository.hookManager().OnDebridSkipStreamCheck().Trigger(skipCheckEvent)
		streamUrl = skipCheckEvent.StreamURL

		// Default prevented, we check if we can stream the file
		if skipCheckEvent.DefaultPrevented {
			run.moveOnce(domain.StartWaitingLink, "a plugin asked to check that the link plays")
			s.repository.logger.Debug().Msg("debridstream: Stream URL received, checking stream file")
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusDownloading,
				TorrentName: selectedTorrent.Name,
				Message:     "Checking stream file...",
			})

			retries := 0

		streamUrlCheckLoop:
			for { // Retry loop for a total of 4 times (32 seconds)
				select {
				case <-ctx.Done():
					run.move(domain.StartCancelled, cancelledReason)
					s.repository.logger.Debug().Msg("debridstream: Context cancelled, stopping stream")
					return
				default:
					// Check if we can stream the URL
					if canStream, reason := CanStream(streamUrl); !canStream {
						if retries >= skipCheckEvent.Retries {
							run.move(domain.StartFailed, "the link doesn't play: "+reason)
							s.repository.logger.Error().Msg("debridstream: Cannot stream the file")
							s.notifyDirect(slot, DirectStreamFailed)
							failedLate()

							ws.SendEvent(events.DebridStreamState, StreamState{
								Status:      StreamStatusFailed,
								TorrentName: selectedTorrent.Name,
								Message:     fmt.Sprintf("Cannot stream this file: %s", reason),
							})
							return
						}
						s.repository.logger.Warn().Msg("debridstream: Rechecking stream file in 8 seconds")
						ws.SendEvent(events.DebridStreamState, StreamState{
							Status:      StreamStatusDownloading,
							TorrentName: selectedTorrent.Name,
							Message:     "Checking stream file...",
						})
						retries++
						// A cancel ends the wait; the loop then stops as cancelled.
						retryWait := time.NewTimer(time.Duration(skipCheckEvent.RetryDelay) * time.Second)
						select {
						case <-retryWait.C:
						case <-ctx.Done():
							retryWait.Stop()
						}
						continue
					}
					break streamUrlCheckLoop
				}
			}
		}

		s.repository.logger.Debug().Msg("debridstream: Stream is ready")
		if opts.PlaybackType == PlaybackTypeBrowser {
			// #100: a browser's start chooses how the file plays before it is ready.
			run.move(domain.StartChoosingPath, "the link came; choosing how this device plays the file")
		} else {
			run.move(domain.StartReady, "the link came")
		}

		// Signal to the client that the torrent is ready to stream
		ws.SendEvent(events.DebridStreamState, StreamState{
			Status:      StreamStatusReady,
			TorrentName: selectedTorrent.Name,
			Message:     "Ready to stream the file",
		})

		if ctx.Err() != nil {
			run.move(domain.StartCancelled, cancelledReason)
			s.repository.logger.Debug().Msg("debridstream: Context cancelled, stopping stream")
			return
		}

		windowTitle := media.GetPreferredTitle()
		if !media.IsMovieOrSingleEpisode() {
			windowTitle += fmt.Sprintf(" - Episode %s", aniDbEpisode)
		}

		event := &DebridSendStreamToMediaPlayerEvent{
			WindowTitle:  windowTitle,
			StreamURL:    streamUrl,
			Media:        media.ToBaseAnime(),
			AniDbEpisode: aniDbEpisode,
			PlaybackType: string(opts.PlaybackType),
		}
		err = s.repository.hookManager().OnDebridSendStreamToMediaPlayer().Trigger(event)
		if err != nil {
			s.repository.logger.Err(err).Msg("debridstream: Failed to send stream to media player")
		}
		streamUrl = event.StreamURL
		media := event.Media
		playbackType := StreamPlaybackType(event.PlaybackType)

		if event.DefaultPrevented {
			s.repository.logger.Debug().Msg("debridstream: Stream prevented by hook")
			return
		}

		slot.setStreamURL(streamUrl)
		s.notifyDirect(slot, DirectStreamReady)
		// Garceslab Anime: which file the device plays (never the link), for the subtitle translation.
		fileEvent := playback.StreamEvent{
			ClientID: opts.ClientId, ProfileID: profileID, Provider: provider.GetSettings().ID,
			InfoHash: selectedTorrent.InfoHash, FileID: fileId, FilePath: filepath,
			MediaID: opts.MediaId, Episode: opts.EpisodeNumber,
		}
		s.repository.publishStream(playback.StreamReadyTopic, fileEvent)
		// #100 §5: image subtitles become text when the wanted subtitles are only images.
		ocrFile := domain.OCRFile{Provider: fileEvent.Provider, InfoHash: fileEvent.InfoHash, FileID: fileId}
		s.repository.requestOCR(ctx, fileEvent, ocrFile, streamUrl)

		switch playbackType {
		case PlaybackTypeNone:
			// No playback type selected, just signal to the client that the stream is ready
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusReady,
				TorrentName: selectedTorrent.Name,
				Message:     "External player link sent",
			})
		case PlaybackTypeNoneAndAwait:
			// No playback type selected, just signal to the client that the stream is ready
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusReady,
				TorrentName: selectedTorrent.Name,
				Message:     "External player link sent",
			})
			ready()

		case PlaybackTypeDefault:
			// The desktop media player on the server's computer is parked
			// (internal/parked/mediaplayers, issue #143): fail with the parked message instead.
			s.repository.logger.Debug().Msg("debridstream: Desktop media players are parked")
			run.move(domain.StartFailed, "the desktop media player is parked")
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusFailed,
				TorrentName: selectedTorrent.Name,
				Message:     fmt.Sprintf("Failed to send the stream to the media player, %v", parking.Error(desktopMediaPlayersFeature)),
			})
			slot.setStreamURL("")
			failedLate()
			return

		case PlaybackTypeExternalPlayer:
			// #100 §5: the file the device plays directly (the TV's direct play), so its OCR tracks
			// of image subtitles are listed for it, as for a browser start.
			s.rememberRelease(opts.ClientId, opts.MediaId, opts.EpisodeNumber, selectedTorrent, fileId, ocrFile.Provider)
			// Send the external player link
			ws.SendEventTo(opts.ClientId, events.ExternalPlayerOpenURL, ExternalPlayerLinkPayload{
				Url:           streamUrl,
				MediaId:       opts.MediaId,
				EpisodeNumber: opts.EpisodeNumber,
				MediaTitle:    media.GetPreferredTitle(),
				Torrent:       selectedTorrent,
				FileId:        fileId,
				// Garceslab Anime: the file's subtitle translation state (bounded wait).
				SubtitleTranslation: s.repository.subtitleTranslation(ctx, subtranslate.FileRequest{
					ProfileID: profileID, ClientID: opts.ClientId, Provider: fileEvent.Provider,
					InfoHash: fileEvent.InfoHash, FileID: fileId, FilePath: filepath,
					MediaID: opts.MediaId, Episode: opts.EpisodeNumber, Position: -1,
				}),
			}, true) // Garceslab Anime: never log the debrid link

			// Signal to the client that the torrent has started playing (remove loading status)
			// We can't know for sure
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusReady,
				TorrentName: selectedTorrent.Name,
				Message:     "External player link sent",
			})
		case PlaybackTypeBrowser:
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusReady,
				TorrentName: selectedTorrent.Name,
				Message:     "",
			})
			s.rememberRelease(opts.ClientId, opts.MediaId, opts.EpisodeNumber, selectedTorrent, fileId, ocrFile.Provider)
			direct, releaseRelay, err := s.playInBrowser(ctx, browserStart, run, opts, streamUrl, media, ocrFile)
			if err != nil {
				failedLate()
				return
			}
			if !direct {
				// Converted: the player has the session's playlist; it learns the file's translation
				// too (Spanish subtitles made on the server, #385), bound to this stream.
				s.announceSubtitleTranslation(slot, opts, profileID, fileEvent, fileId, filepath)
				break
			}
			// The browser plays the file as it is, through the server's relay (PR 1's path), with
			// the relay's lane it took.
			if err := s.repository.directStreamManager.PlayDebridStream(ctx, filepath, PlayDebridStreamOptions{
				StreamUrl: streamUrl, MediaId: media.ID, AnidbEpisode: opts.AniDBEpisode, Media: media,
				Torrent: selectedTorrent, FileId: fileId, UserAgent: opts.UserAgent, ClientId: opts.ClientId,
				OnFailed: func() {
					run.move(domain.StartFailed, "the player couldn't load the file")
					releaseRelay()
					failedLate()
				},
			}); err != nil {
				err = logging.RedactServiceError(err)
				run.move(domain.StartFailed, "the player couldn't prepare the stream: "+err.Error())
				releaseRelay()
				failedLate()
				return
			}
			s.announceSubtitleTranslation(slot, opts, profileID, fileEvent, fileId, filepath)
		case PlaybackTypeNativePlayer:
			ws.SendEvent(events.DebridStreamState, StreamState{
				Status:      StreamStatusReady,
				TorrentName: selectedTorrent.Name,
				Message:     "",
			})

			if !s.repository.directStreamManager.IsOpenActive(opts.ClientId) {
				run.move(domain.StartCancelled, playerClosedReason)
				return
			}
			err := s.repository.directStreamManager.PlayDebridStream(ctx, filepath, PlayDebridStreamOptions{
				StreamUrl:    streamUrl,
				MediaId:      media.ID,
				AnidbEpisode: opts.AniDBEpisode,
				Media:        media,
				Torrent:      selectedTorrent,
				FileId:       fileId,
				UserAgent:    opts.UserAgent,
				ClientId:     opts.ClientId,
				AutoSelect:   false,
				// #257: the player's own late failures free the slot too
				OnFailed: func() {
					run.move(domain.StartFailed, "the player couldn't load the file")
					failedLate()
				},
			})
			if err != nil {
				err = logging.RedactServiceError(err)
				run.move(domain.StartFailed, "the player couldn't prepare the stream: "+err.Error())
				s.repository.logger.Error().Err(err).Msg("directstream: Failed to prepare new stream")
				failedLate()
				return
			}
			// #100 §5: the relayed file the device plays (its OCR tracks).
			s.rememberRelease(opts.ClientId, opts.MediaId, opts.EpisodeNumber, selectedTorrent, fileId, ocrFile.Provider)
			s.announceSubtitleTranslation(slot, opts, profileID, fileEvent, fileId, filepath)
		}

		go func() {
			defer util.HandlePanicInModuleThen("debridstream/AddBatchHistory", func() {})

			if selectedTorrent.IsBatch {
				_ = db_bridge.InsertTorrentstreamHistory(s.repository.db, media.GetID(), selectedTorrent, opts.BatchEpisodeFiles)

				ws.SendEvent(events.InvalidateQueries, []string{events.GetTorrentstreamBatchHistoryEndpoint})
			}
		}()
	}(ctx)

	ws.SendEvent(events.DebridStreamState, StreamState{
		Status:      StreamStatusStarted,
		TorrentName: selectedTorrent.Name,
		Message:     "Stream started",
	})
	s.repository.logger.Info().Msg("debridstream: Stream started")

	if opts.PlaybackType == PlaybackTypeNoneAndAwait {
		s.repository.logger.Debug().Msg("debridstream: Waiting for stream to be ready")
		<-readyCh
		ws.SendEvent(events.HideIndefiniteLoader, "debridstream")
		if awaitErr != nil {
			return awaitErr // the link step already told the viewer sessions (#267)
		}
	}

	return nil
}
