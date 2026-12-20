package plugin

import (
	"context"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/platform"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/modules/extensions/application/plugin/prompt"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	playback "seanime/internal/modules/playback/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/player"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type AppContextModules struct {
	IsOfflineRef           *util.Ref[bool]
	Database               *db.Database
	AnimeLibraryPaths      *[]string
	AnilistPlatformRef     *util.Ref[platform.Platform]
	AnilistTransport       *anilistapi.Transport
	MetadataProviderRef    *util.Ref[metadata_provider.Provider]
	WSEventManager         events.WSEventManagerInterface
	TorrentRepository      *torrent.Repository
	DebridClientRepository playback.DebridClient
	// DebridSettings returns the settings the debrid provider was set from (the playback module).
	DebridSettings                  func() *models.DebridSettings
	ContinuityManager               continuity.Manager
	FileCacher                      *filecache.Cacher
	MediastreamRepository           player.Transcoder
	TorrentstreamRepository         *torrentstream.Repository
	FillerManager                   *fillermanager.FillerManager
	VideoCore                       player.VideoCore
	MediacoreCoordinator            player.Coordinator
	DirectStreamManager             player.DirectStreams
	AutoSelect                      releases.AutoSelect
	OnRefreshAnilistAnimeCollection func()
	OnRefreshAnilistMangaCollection func()
	PromptManager                   *prompt.Manager
	// ProfileContext and ProfileContextFor give the profile a plugin acts for (profiles.go); core
	// sets them from the profiles runtime.
	ProfileContext    func() context.Context
	ProfileContextFor func(mediaID int) (ctx context.Context, reason string)
	Auth              AuthActions
	Anilist           AnilistActions
	Settings          SettingsActions
	Extensions        ExtensionActions
}

type AuthActions struct {
	Login  func(token string) error
	Logout func() error
}

type AnilistActions struct {
	UseOfficialClient func() error
	UseCustomClient   func(config anilistapi.CustomClientConfig) error
}

type SettingsActions struct {
	OnSaved              func(settings *models.Settings)
	OnMediastreamSaved   func(settings *models.MediastreamSettings)
	OnTorrentstreamSaved func(settings *models.TorrentstreamSettings)
	OnDebridSaved        func(settings *models.DebridSettings)
}

type ExtensionActions struct {
	SetDisabled func(id string, disabled bool) error
	GetName     func(id string) string
}

// AppContext allows plugins to interact with core modules.
// It binds JS APIs to the Goja runtimes for that purpose.
type AppContext interface {
	// SetModulesPartial sets modules if they are not nil
	SetModulesPartial(AppContextModules)
	// SetLogger sets the logger for the context
	SetLogger(logger *zerolog.Logger)

	Database() mo.Option[*db.Database]
	VideoCore() mo.Option[player.VideoCore]
	MediacoreCoordinator() mo.Option[player.Coordinator]
	DirectStreamManager() mo.Option[player.DirectStreams]
	AnilistPlatformRef() mo.Option[*util.Ref[platform.Platform]]
	MetadataProviderRef() mo.Option[*util.Ref[metadata_provider.Provider]]
	WSEventManager() mo.Option[events.WSEventManagerInterface]

	IsOffline() bool

	BindApp(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension)
	// BindStorage binds $storage to the Goja runtime
	BindStorage(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension, scheduler gojautil.AsyncScheduler) *Storage
	// BindAnilist binds $anilist to the Goja runtime
	BindAnilist(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension, scheduler gojautil.AsyncScheduler)
	// BindAnilistCustomClient binds runtime client swap APIs to $anilist
	BindAnilistCustomClient(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension, scheduler gojautil.AsyncScheduler)
	// BindDatabase binds $database to the Goja runtime
	BindDatabase(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension)
	// BindSystem binds $system to the Goja runtime
	BindSystem(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension, scheduler gojautil.AsyncScheduler)

	// BindPlaybackToContextObj binds 'playback' to the UI context object
	BindPlaybackToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindVideoCoreToContextObj binds 'videoCore' to the UI context object
	BindVideoCoreToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindCronToContextObj binds 'cron' to the UI context object
	BindCronToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) *Cron

	// BindAuthToContextObj binds 'auth' to the UI context object
	BindAuthToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindAppSettingsToContextObj binds 'appSettings' to the UI context object
	BindAppSettingsToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// Ask prompts the user for permission before an action is performed
	Ask(ext *extension.Extension, opts prompt.Options) error

	// BindExtensionsToContextObj binds 'extensions' to the UI context object
	BindExtensionsToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindDownloaderToContextObj binds 'downloader' to the UI context object
	BindDownloaderToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindMangaToContextObj binds 'manga' to the UI context object
	BindMangaToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindAnimeToContextObj binds 'anime' to the UI context object
	BindAnimeToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindDiscordToContextObj binds 'discord' to the UI context object
	BindDiscordToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindContinuityToContextObj binds 'continuity' to the UI context object
	BindContinuityToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindTorrentClientToContextObj binds 'torrentClient' to the UI context object
	BindTorrentClientToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindTorrentstreamToContextObj binds 'torrentstream' to the UI context object
	BindTorrentstreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindDebridToContextObj binds 'debrid' to the UI context object
	BindDebridToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindDebridstreamToContextObj binds 'debridstream' to the UI context object
	BindDebridstreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindMediastreamToContextObj binds 'mediastream' to the UI context object
	BindMediastreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindOnlinestreamToContextObj binds 'onlinestream' to the UI context object
	BindOnlinestreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindFillerManagerToContextObj binds 'fillerManager' to the UI context object
	BindFillerManagerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindAutoDownloaderToContextObj binds 'autoDownloader' to the UI context object
	BindAutoDownloaderToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindAutoScannerToContextObj binds 'autoScanner' to the UI context object
	BindAutoScannerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindAutoSelectToContextObj binds 'autoSelect' to the UI context object
	BindAutoSelectToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindScannerToContextObj binds 'scanner' to the UI context object
	BindScannerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindTorrentSearchToContextObj binds 'torrentSearch' to the UI context object
	BindTorrentSearchToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindFileCacherToContextObj binds 'fileCacher' to the UI context object
	BindFileCacherToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	// BindExternalPlayerLinkToContextObj binds 'externalPlayerLink' to the UI context object
	BindExternalPlayerLinkToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler)

	DropPluginData(extId string)

	// SetPluginDataStore sets the store of the plugins' $storage data (the extensions module's
	// infrastructure); without it, $storage fails as without a database.
	SetPluginDataStore(store PluginDataStore)

	// HookManager is the hook manager the plugins bind their hooks to and the plugin API
	// triggers hooks on: the server's, which the extension repository sets (SetHookManager)
	// before it loads any plugin.
	HookManager() hook.Manager
	// SetHookManager sets the hook manager (nil is ignored).
	SetHookManager(m hook.Manager)
}

////////////////////////////////////////////////////////////////////////////

type AppContextImpl struct {
	logger *zerolog.Logger

	// modules is the current set of the app's modules, an immutable snapshot (#298).
	// SetModulesPartial builds a new snapshot and swaps it in; plugin code reads it with mods(),
	// lock-free, so a refresh during a plugin call is not a data race and a plugin callback never
	// waits on (or deadlocks with) a refresh.
	modules atomic.Pointer[appModules]
	// modulesMu serializes the writers (SetModulesPartial), so two refreshes don't lose each
	// other's fields. Readers never take it.
	modulesMu sync.Mutex

	// storages holds the plugins' shared $storage state (storage.go).
	storages *storageRegistry
	// pluginData keeps the plugins\' $storage data (SetPluginDataStore).
	pluginData PluginDataStore

	// hooks is the hook manager (HookManager, SetHookManager).
	hooks atomic.Pointer[hook.Manager]
}

// appModules are the app's modules and actions the plugin API uses. A snapshot is never modified
// once it is stored in AppContextImpl.modules.
type appModules struct {
	animeLibraryPaths mo.Option[[]string]

	wsEventManager                  mo.Option[events.WSEventManagerInterface]
	database                        mo.Option[*db.Database]
	anilistPlatformRef              mo.Option[*util.Ref[platform.Platform]]
	anilistTransport                *anilistapi.Transport // the process-wide AniList request state
	metadataProviderRef             mo.Option[*util.Ref[metadata_provider.Provider]]
	fillerManager                   mo.Option[*fillermanager.FillerManager]
	torrentRepository               mo.Option[*torrent.Repository]
	debridClientRepository          mo.Option[playback.DebridClient]
	debridSettings                  mo.Option[func() *models.DebridSettings]
	torrentstreamRepository         mo.Option[*torrentstream.Repository]
	mediastreamRepository           mo.Option[player.Transcoder]
	continuityManager               mo.Option[continuity.Manager]
	fileCacher                      mo.Option[*filecache.Cacher]
	onRefreshAnilistAnimeCollection mo.Option[func()]
	onRefreshAnilistMangaCollection mo.Option[func()]
	videoCore                       mo.Option[player.VideoCore]
	mediacoreCoordinator            mo.Option[player.Coordinator]
	directStreamManager             mo.Option[player.DirectStreams]
	isOfflineRef                    *util.Ref[bool]
	autoSelect                      mo.Option[releases.AutoSelect]
	promptManager                   mo.Option[*prompt.Manager]
	profileContext                  func() context.Context
	profileContextFor               func(mediaID int) (ctx context.Context, reason string)
	auth                            AuthActions
	anilist                         AnilistActions
	settings                        SettingsActions
	extensions                      ExtensionActions
}

func NewAppContext() AppContext {
	appCtx := &AppContextImpl{
		logger:   new(zerolog.Nop()),
		storages: newStorageRegistry(),
	}
	appCtx.modules.Store(&appModules{isOfflineRef: util.NewRef(false)})

	return appCtx
}

// mods returns the current modules snapshot. Read it once per call where the call uses several
// modules; never modify it.
func (a *AppContextImpl) mods() *appModules {
	if m := a.modules.Load(); m != nil {
		return m
	}
	return &appModules{} // a context never given modules (a zero AppContextImpl in tests): none set
}

func (a *AppContextImpl) HookManager() hook.Manager {
	if m := a.hooks.Load(); m != nil {
		return *m
	}
	// Garceslab Anime (S-18b (e)): an app context the repository didn't build (tests) gets a
	// manager of its own on first use (there is no package-level one to fall back to), so its
	// plugins' hooks and the plugin API's triggers still meet.
	m := hook.NewHookManager(hook.NewHookManagerOptions{Logger: a.logger})
	if a.hooks.CompareAndSwap(nil, &m) {
		return m
	}
	return *a.hooks.Load()
}

func (a *AppContextImpl) SetHookManager(m hook.Manager) {
	if m == nil {
		return
	}
	a.hooks.Store(&m)
}

func (a *AppContextImpl) IsOffline() bool {
	return a.mods().isOfflineRef.Get()
}

func (a *AppContextImpl) SetLogger(logger *zerolog.Logger) {
	a.logger = logger
}

func (a *AppContextImpl) Database() mo.Option[*db.Database] {
	return a.mods().database
}

func (a *AppContextImpl) VideoCore() mo.Option[player.VideoCore] {
	return a.mods().videoCore
}

func (a *AppContextImpl) MediacoreCoordinator() mo.Option[player.Coordinator] {
	return a.mods().mediacoreCoordinator
}

func (a *AppContextImpl) DirectStreamManager() mo.Option[player.DirectStreams] {
	return a.mods().directStreamManager
}

func (a *AppContextImpl) AnilistPlatformRef() mo.Option[*util.Ref[platform.Platform]] {
	return a.mods().anilistPlatformRef
}

func (a *AppContextImpl) MetadataProviderRef() mo.Option[*util.Ref[metadata_provider.Provider]] {
	return a.mods().metadataProviderRef
}

func (a *AppContextImpl) WSEventManager() mo.Option[events.WSEventManagerInterface] {
	return a.mods().wsEventManager
}

// SetModulesPartial sets the given modules (a nil field keeps the current one). It builds a new
// snapshot from the current one and swaps it in, so calls already running keep the snapshot they
// read.
func (a *AppContextImpl) SetModulesPartial(modules AppContextModules) {
	// Read the torrent stream's auto select before taking the lock: no outside code runs under it.
	var autoSelect releases.AutoSelect
	if modules.TorrentstreamRepository != nil {
		autoSelect = modules.TorrentstreamRepository.GetAutoSelect() // nil without the releases module (mobile/)
	}

	a.modulesMu.Lock()
	defer a.modulesMu.Unlock()
	next := *a.mods() // a copy: the current snapshot is never modified
	m := &next

	if modules.IsOfflineRef != nil {
		m.isOfflineRef = modules.IsOfflineRef
	}

	if modules.Database != nil {
		m.database = mo.Some(modules.Database)
	}

	if modules.AnimeLibraryPaths != nil {
		m.animeLibraryPaths = mo.Some(slices.Clone(*modules.AnimeLibraryPaths)) // the snapshot owns its copy
	}

	if modules.MetadataProviderRef.IsPresent() {
		m.metadataProviderRef = mo.Some(modules.MetadataProviderRef)
	}

	if modules.AnilistPlatformRef.IsPresent() {
		m.anilistPlatformRef = mo.Some(modules.AnilistPlatformRef)
	}

	if modules.AnilistTransport != nil {
		m.anilistTransport = modules.AnilistTransport
	}

	if modules.FillerManager != nil {
		m.fillerManager = mo.Some(modules.FillerManager)
	}

	if modules.OnRefreshAnilistAnimeCollection != nil {
		m.onRefreshAnilistAnimeCollection = mo.Some(modules.OnRefreshAnilistAnimeCollection)
	}

	if modules.OnRefreshAnilistMangaCollection != nil {
		m.onRefreshAnilistMangaCollection = mo.Some(modules.OnRefreshAnilistMangaCollection)
	}

	if modules.WSEventManager != nil {
		m.wsEventManager = mo.Some(modules.WSEventManager)
	}

	if modules.ContinuityManager != nil {
		m.continuityManager = mo.Some(modules.ContinuityManager)
	}

	if modules.TorrentRepository != nil {
		m.torrentRepository = mo.Some(modules.TorrentRepository)
	}

	if modules.DebridClientRepository != nil {
		m.debridClientRepository = mo.Some(modules.DebridClientRepository)
	}

	if modules.DebridSettings != nil {
		m.debridSettings = mo.Some(modules.DebridSettings)
	}

	if modules.TorrentstreamRepository != nil {
		m.torrentstreamRepository = mo.Some(modules.TorrentstreamRepository)
		if autoSelect != nil {
			m.autoSelect = mo.Some(autoSelect)
		}
	}

	if modules.MediastreamRepository != nil {
		m.mediastreamRepository = mo.Some(modules.MediastreamRepository)
	}

	if modules.FileCacher != nil {
		m.fileCacher = mo.Some(modules.FileCacher)
	}

	if modules.VideoCore != nil {
		m.videoCore = mo.Some(modules.VideoCore)
	}

	if modules.MediacoreCoordinator != nil {
		m.mediacoreCoordinator = mo.Some(modules.MediacoreCoordinator)
	}

	if modules.DirectStreamManager != nil {
		m.directStreamManager = mo.Some(modules.DirectStreamManager)
	}

	if modules.PromptManager != nil {
		m.promptManager = mo.Some(modules.PromptManager)
	}

	if modules.ProfileContext != nil {
		m.profileContext = modules.ProfileContext
	}
	if modules.ProfileContextFor != nil {
		m.profileContextFor = modules.ProfileContextFor
	}

	if modules.Auth.Login != nil {
		m.auth.Login = modules.Auth.Login
	}
	if modules.Auth.Logout != nil {
		m.auth.Logout = modules.Auth.Logout
	}

	if modules.Anilist.UseOfficialClient != nil {
		m.anilist.UseOfficialClient = modules.Anilist.UseOfficialClient
	}
	if modules.Anilist.UseCustomClient != nil {
		m.anilist.UseCustomClient = modules.Anilist.UseCustomClient
	}

	if modules.Settings.OnSaved != nil {
		m.settings.OnSaved = modules.Settings.OnSaved
	}
	if modules.Settings.OnMediastreamSaved != nil {
		m.settings.OnMediastreamSaved = modules.Settings.OnMediastreamSaved
	}
	if modules.Settings.OnTorrentstreamSaved != nil {
		m.settings.OnTorrentstreamSaved = modules.Settings.OnTorrentstreamSaved
	}
	if modules.Settings.OnDebridSaved != nil {
		m.settings.OnDebridSaved = modules.Settings.OnDebridSaved
	}

	if modules.Extensions.SetDisabled != nil {
		m.extensions.SetDisabled = modules.Extensions.SetDisabled
	}
	if modules.Extensions.GetName != nil {
		m.extensions.GetName = modules.Extensions.GetName
	}

	a.modules.Store(m)
}

func (a *AppContextImpl) SetPluginDataStore(store PluginDataStore) {
	a.pluginData = store
}

func (a *AppContextImpl) DropPluginData(extId string) {
	db, ok := a.mods().database.Get()
	if !ok {
		return
	}

	if a.pluginData == nil {
		return
	}
	err := a.pluginData.DeleteAll(db, extId)
	if err != nil {
		a.logger.Error().Err(err).Msg("Failed to drop plugin data")
	}
}
