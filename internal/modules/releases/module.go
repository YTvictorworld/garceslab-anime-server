// Package releases is the releases module: choosing a release for an episode (auto-select, with
// the subtitle-aware track probe and the "same work?" check), finding the episode's file in a
// release (the torrent analysis, with the matching rules that were the local scanner's) and the
// episode availability monitor (refactor step S-14; see README.md).
//
// This file wires the module (only internal/host imports it): New builds the services from what
// host passes in Deps. Other code uses the module only through contracts/.
package releases

import (
	"context"
	"io"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/releases/webapi"

	"seanime/internal/catalog/metadata_provider"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	analyzer "seanime/internal/modules/releases/application/analyzer"
	"seanime/internal/modules/releases/application/autoselect"
	"seanime/internal/modules/releases/application/availability"
	"seanime/internal/modules/releases/application/trackprobe"
	releases "seanime/internal/modules/releases/contracts"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"

	"github.com/rs/zerolog"
)

// Deps is what the module needs. core.NewApp builds them (the torrent search, the metadata
// provider and the AniList platform are still legacy), so internal/host passes New to core as
// a constructor (core.ConfigOptions.NewReleases).
type Deps struct {
	Logger              *zerolog.Logger
	TorrentRepository   *itorrent.Repository
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	PlatformRef         *util.Ref[platform.Platform]
	// HookManager is the server's hook manager (the extensions module's, refactor step S-18b
	// (d)): the file analysis' plugin hooks run on it.
	HookManager hook.Manager
}

// Module is the releases module. It has no routes and no background work of its own: the torrent
// search and auto-select profile routes are its Web (NewWeb, refactor step S-19 (b)), which host
// mounts, and the availability monitor is started and stopped by its user (core).
type Module struct {
	deps Deps
	// franchises is the "same work?" check's relations cache, shared by every auto-select (it was
	// a package-level variable of the auto-select).
	franchises *autoselect.FranchiseCache
	// langs is the language table and rules the name rules (word lists and regular expressions)
	// of every auto-select and track probe: built once here, since the module keeps no
	// package-level variables and building them per call made ranking a search ten times slower.
	langs *trackprobe.Languages
	rules *autoselect.NameRules
}

var _ releases.Releases = (*Module)(nil)

// New builds the module from its Deps.
func New(deps Deps) *Module {
	langs := trackprobe.NewLanguages()
	return &Module{deps: deps, franchises: autoselect.NewFranchiseCache(), langs: langs, rules: autoselect.NewNameRules(langs)}
}

// NewAutoSelect builds an auto-select for one user (releases.Releases).
func (m *Module) NewAutoSelect(opts releases.AutoSelectOptions) releases.AutoSelect {
	logger := opts.Logger
	if logger == nil {
		logger = m.deps.Logger
	}
	return autoselect.New(&autoselect.NewAutoSelectOptions{
		Logger:            logger,
		TorrentRepository: m.deps.TorrentRepository,
		MetadataProvider:  m.deps.MetadataProviderRef,
		Platform:          m.deps.PlatformRef,
		OnEvent:           opts.OnEvent,
		OnStatus:          opts.OnStatus,
		OnStatusCtx:       opts.OnStatusCtx,
		Franchises:        m.franchises,
		Rules:             m.rules,
		HookManager:       m.deps.HookManager,
	})
}

// TorrentAnalyzer finds an episode's file in a release (releases.Releases).
func (m *Module) TorrentAnalyzer() releases.TorrentAnalyzer { return torrentAnalyzer{m: m} }

// NewTrackProbeCache opens the track probe's cache (releases.Releases).
func (m *Module) NewTrackProbeCache(dir string) releases.TrackProbeCache {
	return trackprobe.NewCache(dir, 0)
}

// NewTrackPreference builds a track preference from the TV player's settings (releases.Releases).
func (m *Module) NewTrackPreference(subtitles, audio, ignoredLabels string) releases.TrackPreference {
	return releases.TrackPreference(autoselect.NewTrackPreferenceWith(m.langs, subtitles, audio, ignoredLabels))
}

// ParseLanguages parses a comma-separated language list (releases.Releases).
func (m *Module) ParseLanguages(list string) []string { return m.langs.ParseList(list) }

// torrentAnalyzer is the contract's TorrentAnalyzer over the analyzer.
type torrentAnalyzer struct{ m *Module }

func (a torrentAnalyzer) AnalyzeTorrentFiles(opts releases.AnalyzeOptions) (releases.TorrentAnalysis, error) {
	analysis, err := analyzer.NewAnalyzer(&analyzer.NewAnalyzerOptions{
		Logger:              opts.Logger,
		Filepaths:           opts.Filepaths,
		Media:               opts.Media,
		PlatformRef:         a.m.deps.PlatformRef,
		MetadataProviderRef: a.m.deps.MetadataProviderRef,
		ForceMatch:          opts.ForceMatch,
		HookManager:         a.m.deps.HookManager,
	}).AnalyzeTorrentFiles()
	if err != nil {
		return nil, err
	}
	return torrentAnalysis{analysis}, nil
}

// torrentAnalysis is the contract's TorrentAnalysis over an analysis.
type torrentAnalysis struct{ a *analyzer.Analysis }

func (t torrentAnalysis) GetFileByAniDBEpisode(episode string) (releases.AnalyzedFile, bool) {
	f, ok := t.a.GetFileByAniDBEpisode(episode)
	if !ok || f == nil {
		return nil, false
	}
	return f, true
}

// EpisodeAvailability is the monitor of "is this recent episode out yet" that core keeps: it adds
// the status to the episodes it is given, and checks them in the background until Stop.
type EpisodeAvailability interface {
	WithEpisodes(episodes []*anime.Episode) []*anime.Episode
	Stop()
}

// NewEpisodeAvailability builds the episode availability monitor: search answers whether a
// provider has a release of an episode, providerID names the selected provider, and onUpdated
// runs when a status changes. The caller stops it.
func NewEpisodeAvailability(
	search func(context.Context, string, *anilist.BaseAnime, int) (bool, error),
	providerID func() (string, bool),
	onUpdated func(),
) EpisodeAvailability {
	return availability.NewMonitor(search, providerID, onUpdated)
}

// TrackProbeStatsCommand is the command line word of the track probe cache report
// ("seanime trackprobe-stats").
const TrackProbeStatsCommand = trackprobe.StatsCommand

// Web is the releases routes that moved from internal/handlers (refactor step S-19 (b)): the
// torrent search and the server's auto-select profile. internal/host builds them with NewWeb and
// mounts them on the normal server and on the mobile server, which has no releases module.
type (
	Web             = webapi.Handler
	WebDeps         = webapi.Deps
	WebApp          = webapi.App
	WebProfileHooks = webapi.ProfileHooks
)

// NewWeb builds the releases routes from the legacy app (an adapter over core.App) and the
// profiles module's hooks.
func NewWeb(deps WebDeps) *Web { return webapi.NewHandler(deps) }

// RunTrackProbeStats prints the track probe cache report and returns the exit code.
func RunTrackProbeStats(args []string, stdout, stderr io.Writer) int {
	return trackprobe.RunStatsCommand(args, stdout, stderr)
}
