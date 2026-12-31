package host

// The automatic subtitle translation module's ports (Garceslab Anime,
// docs/features/subtitle-translation-implementation.md, step 10): adapters over core.App's
// profiles, AniList platform, watch history, debrid client and websocket, and over the playback
// module's release choice and track probe cache.

import (
	"context"
	"errors"
	"regexp"
	"seanime/internal/core"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/modules/playback"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/modules/security"
	"seanime/internal/modules/subtranslate"
	"seanime/internal/shared/logging"
	"seanime/internal/shared/thermal"
	"strings"
	"time"
)

// subtranslateDeps builds the module's ports from core.App (Logger, Bus and DataDir come from
// host's Deps in activeModules).
func subtranslateDeps(app *core.App, thermometer *thermal.Shared) subtranslate.Deps {
	d := subtranslate.Deps{
		Provider: func() (debrid.Provider, error) {
			if app.DebridClientRepository == nil {
				return nil, errNoDebridClient
			}
			return app.DebridClientRepository.GetProvider()
		},
		Catalog:  subtranslateCatalog{platform: app.AnilistPlatformRef.Get},
		Opening:  chapterOpening{},
		ClientID: security.RequestClientID,
		// One temperature reader for the server: video conversion reads the same one (#100).
		Thermometer: thermometer,
	}
	if app.ProfilesParts != nil && app.ProfilesParts.Settings != nil {
		d.Prefs = subtranslatePrefs{store: app.ProfilesParts.Settings}
	}
	if app.ContinuityManager != nil {
		d.Resume = subtranslateResume{history: app.ContinuityManager}
	}
	if app.WSEventManager != nil {
		d.Events = subtranslateEvents{ws: app.WSEventManager}
	}
	if m := playbackModuleOf(app); m != nil {
		d.Finder = subtranslateFinder{playback: m}
		if cache := m.TrackProbeCache(); cache != nil {
			d.TrackCache = cache
		}
		// #100 §5.4: a ready OCR track of image subtitles is a translation source.
		d.OCR = m.OCRTracks()
	}
	return d
}

var errNoDebridClient = errors.New("no debrid client")

// playerPrefsReader is the part of the profile settings store the prefs adapter reads.
type playerPrefsReader interface {
	PlayerPrefs(ctx context.Context, profileID int64) (*settings.PlayerPrefs, error)
}

// subtranslatePrefs reads a profile's player preferences: automatic translation on/off (the
// only translation choice of a profile), the subtitle languages (shared by the TV and the web) and
// the TV's ignored labels, the auto skip of the opening.
type subtranslatePrefs struct{ store playerPrefsReader }

func (p subtranslatePrefs) Prefs(ctx context.Context, profileID int64) (subtranslate.PrefsValues, error) {
	prefs, err := p.store.PlayerPrefs(ctx, profileID)
	if err != nil {
		return subtranslate.PrefsValues{}, err
	}
	var v subtranslate.PrefsValues
	if prefs == nil {
		return v, nil
	}
	// The subtitle languages are shared by the TV and the web (#393).
	prefs = prefs.Resolved()
	if sh := prefs.Shared; sh != nil && sh.PreferredSubtitleLanguages != nil {
		v.SubtitleLanguages = *sh.PreferredSubtitleLanguages
	}
	// Automatic translation on/off is shared too (#101): the portal writes it in `shared`, the TV
	// in `tv`, and the resolved shared value is the profile's latest choice.
	if sh := prefs.Shared; sh != nil {
		v.AutoTranslate = sh.AutoTranslateSubtitles
	}
	if tv := prefs.TV; tv != nil {
		if v.AutoTranslate == nil {
			v.AutoTranslate = tv.AutoTranslateSubtitles
		}
		v.AutoSkipOpening = tv.AutoSkipOpEd
		if tv.IgnoredSubtitleLabels != nil {
			v.IgnoredLabels = *tv.IgnoredSubtitleLabels
		}
	}
	return v, nil
}

// subtranslateCatalog reads a series from the active AniList platform (titles, synopsis, airing)
// and its character names (glossary seeds).
type subtranslateCatalog struct{ platform func() platform.Platform }

var errNoPlatform = errors.New("no AniList platform")

func (c subtranslateCatalog) Series(ctx context.Context, mediaID int) (subtranslate.SeriesInfo, error) {
	var p platform.Platform
	if c.platform != nil {
		p = c.platform()
	}
	if p == nil {
		return subtranslate.SeriesInfo{}, errNoPlatform
	}
	media, err := p.GetAnime(ctx, mediaID)
	if err != nil {
		return subtranslate.SeriesInfo{}, err
	}
	if media == nil {
		return subtranslate.SeriesInfo{}, errNoPlatform
	}
	info := seriesInfoOf(media)
	// The characters are only seeds: the series is answered without them if they can't be read.
	if details, err := p.GetAnimeDetails(ctx, mediaID); err == nil && details != nil {
		info.CharacterNames = characterNames(details)
	}
	return info, nil
}

func seriesInfoOf(media *anilist.BaseAnime) subtranslate.SeriesInfo {
	var info subtranslate.SeriesInfo
	seen := map[string]bool{}
	add := func(s *string) {
		if s == nil || strings.TrimSpace(*s) == "" || seen[*s] {
			return
		}
		seen[*s] = true
		info.Titles = append(info.Titles, *s)
	}
	if t := media.Title; t != nil {
		add(t.English)
		add(t.Romaji)
		add(t.Native)
		add(t.UserPreferred)
	}
	for _, s := range media.Synonyms {
		add(s)
	}
	info.Title = media.GetPreferredTitle()
	if media.Description != nil {
		info.Synopsis = *media.Description
	}
	info.Releasing = media.Status != nil && *media.Status == anilist.MediaStatusReleasing
	if next := media.NextAiringEpisode; next != nil {
		info.NextEpisode = next.Episode
		info.NextAiringAt = time.Unix(int64(next.AiringAt), 0)
	}
	if n := media.GetCurrentEpisodeCount(); n > 0 {
		info.AiredEpisodes = n
	}
	return info
}

func characterNames(details *anilist.AnimeDetailsById_Media) []string {
	var names []string
	seen := map[string]bool{}
	for _, edge := range details.GetCharacters().GetEdges() {
		if edge == nil || edge.Node == nil || edge.Node.Name == nil {
			continue
		}
		for _, s := range []*string{edge.Node.Name.Full, edge.Node.Name.Native} {
			if s != nil && strings.TrimSpace(*s) != "" && !seen[*s] {
				seen[*s] = true
				names = append(names, *s)
			}
		}
	}
	return names
}

// episodeProgressReader is the part of the watch history the resume adapter reads.
type episodeProgressReader interface {
	GetEpisodeProgressCtx(ctx context.Context, mediaIDs []int) (continuity.EpisodeProgressByMedia, error)
}

// subtranslateResume is where a profile left an episode (its per-episode position).
type subtranslateResume struct{ history episodeProgressReader }

func (r subtranslateResume) ResumePosition(ctx context.Context, profileID int64, mediaID, episode int) time.Duration {
	ctx = profiles.WithProfile(ctx, &profiles.Profile{ID: profileID})
	byMedia, err := r.history.GetEpisodeProgressCtx(ctx, []int{mediaID})
	if err != nil {
		return 0
	}
	for _, p := range byMedia[mediaID] {
		if p.EpisodeNumber == episode && !p.Completed && p.PositionSec > 0 {
			return time.Duration(p.PositionSec * float64(time.Second))
		}
	}
	return 0
}

// chapterOpening finds the end of the opening from the file's chapters: the first chapter titled
// "Opening", "OP", "OP1", "Intro"… (no AniSkip lookup: 0 when no chapter says so).
type chapterOpening struct{}

func openingTitle() *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\s*(opening|op|intro|oped|op\s*\d+|opening\s*\d+|op\s*-.*|opening\s*-.*|opening\s*theme)\s*$`)
}

func (chapterOpening) OpeningEnd(_ context.Context, _, _ int, chapters []subtranslate.Chapter) time.Duration {
	re := openingTitle()
	for _, ch := range chapters {
		if re.MatchString(ch.Title) && ch.End > ch.Start && ch.Start < 10*time.Minute {
			return ch.End
		}
	}
	return 0
}

// subtranslateFinder runs the playback module's auto-select for a profile without a stream.
type subtranslateFinder struct{ playback *playback.Module }

func (f subtranslateFinder) Pick(ctx context.Context, profileID int64, mediaID, episode int) (subtranslate.ReleasePick, error) {
	c, err := f.playback.PickRelease(ctx, profileID, mediaID, episode)
	if err != nil {
		// The reason may be shown in the web: never the search's raw error (a tracker's link).
		return subtranslate.ReleasePick{Reason: "no release could be chosen"}, logging.RedactError(err)
	}
	if !c.Found {
		return subtranslate.ReleasePick{Reason: "no release found"}, nil
	}
	return subtranslate.ReleasePick{Found: true, Cached: c.Cached,
		File: subtranslate.FileRef{Provider: c.ProviderID, InfoHash: c.InfoHash, FileID: c.FileID, FilePath: c.FilePath}}, nil
}

// clientEventSender is the part of the websocket event manager the events adapter uses.
type clientEventSender interface {
	SendEventTo(clientID string, t string, payload interface{}, noLog ...bool)
}

// subtranslateEvents sends the translation events only to the asking device, unlogged.
type subtranslateEvents struct{ ws clientEventSender }

func (e subtranslateEvents) SendTo(clientID string, event string, payload any) {
	if clientID == "" {
		return
	}
	e.ws.SendEventTo(clientID, event, payload, true)
}
