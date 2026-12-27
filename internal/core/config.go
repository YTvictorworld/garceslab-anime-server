package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/constants"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/player"
	"seanime/internal/profiles/metadata"
	"seanime/internal/shared/eventbus"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"strconv"

	"github.com/rs/zerolog"
	"github.com/spf13/viper"
)

type Config struct {
	Version string
	Server  struct {
		Host            string
		Port            int
		Offline         bool
		UseBinaryPath   bool // Makes $SEANIME_WORKING_DIR point to the binary's directory
		Systray         bool
		DoHUrl          string
		Password        string
		SecureMode      string   // empty = current baseline defaults, "hardened" opts into a stricter passwordless boundary, "lax" disables baseline request-boundary restrictions, "strict" includes hardened plus extra restrictions
		AccessAllowlist []string // Additional remote hosts/origins allowed through the passwordless API/events boundary
		TrustedProxies  []string // Explicit reverse proxies allowed to supply forwarded client IP/host/proto headers
		ExternalURL     string   // Canonical public URL used for proxy-aware secure cookies and request normalization
		Tls             struct {
			Enabled  bool
			CertPath string
			KeyPath  string
		}
	}
	Database struct {
		Name string
	}
	Web struct {
		AssetDir string
	}
	Logs struct {
		Dir string
	}
	Cache struct {
		Dir          string
		TranscodeDir string
	}
	Offline struct {
		Dir      string
		AssetDir string
	}
	Manga struct {
		DownloadDir string
		LocalDir    string
	}
	Data struct { // Hydrated after config is loaded
		AppDataDir string
		WorkingDir string
	}
	Extensions struct {
		Dir string
	}
	Torrent struct {
		Dir string
	}
	Anilist struct {
		ClientID string
	}
	Experimental struct {
		BuiltinTorrentClient bool
		DummyDebrid          bool
	}
}

type ConfigOptions struct {
	Flags           SeanimeFlags
	OnVersionChange []func(oldVersion string, newVersion string)
	EmbeddedLogo    []byte // The embedded logo
	// Settings are the settings stores internal/host creates and passes in (refactor step S-07).
	Settings SettingsStores
	// ServerLocalAccountCollection reads the anime collection of Seanime's "no account" mode from
	// the parked offline database in offlineDir (internal/host builds it from
	// internal/parked/offline/models). The profile importer offers it as the "server-local-account"
	// source. nil: there is no such source.
	ServerLocalAccountCollection func(offlineDir string) (*anilist.AnimeCollection, bool)
	// OpenDatabase opens seanime.db (<name>.db in dataDir), runs its migrations and builds the
	// app database on it with the given settings stores (internal/host/seanimedb, refactor step
	// S-19 (c): the tables are the modules', which only internal/host puts together). internal/host
	// passes it; the normal server's adds the debrid module's own table and the parked features'
	// tables, the mobile server's doesn't.
	OpenDatabase func(dataDir, name string, logger *zerolog.Logger, stores db.Options) (*db.Database, error)
	// CatalogCache opens the catalog module's two-level cache (catalog-cache.db in dataDir,
	// PLAN §8.8); internal/host passes it. Every AniList cache layer then sits behind it, so
	// catalog reads come from the cache first. nil, or a nil result (the file can't be opened):
	// no catalog cache, the cache layers answer everything network first, as before (mobile/).
	CatalogCache func(dataDir string) anilist.CatalogCache
	// DebridProviders builds the debrid module's provider factory for the debrid client, with
	// the app's logger, database and dummy provider feature flag (internal/host builds it from
	// internal/modules/debrid, refactor step S-13). nil: the debrid client can't set a provider.
	DebridProviders func(logger *zerolog.Logger, database *db.Database, dummyEnabled bool) debrid.ProviderFactory
	// NewContinuity builds the library module's watch history manager ("continue watching",
	// refactor step S-17c) with the app's file cache, logger and database. nil: the app has no
	// continuity manager (mobile/). Garceslab Anime: bus is the server's event bus (the episode
	// progress events).
	NewContinuity func(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database, hooks hook.Manager, bus *eventbus.Bus) continuity.Manager
	// OpenProfiles opens profiles.db and builds the profiles module on it (refactor step S-12;
	// internal/host passes it). nil: the app has no profiles (mobile/).
	OpenProfiles OpenProfilesFunc
	// NewProfileHistory builds the library module's per-profile watch history store on
	// profiles.db (refactor step S-17c). nil: continuity keeps its file cache history (mobile/).
	NewProfileHistory func(db *sqlitex.DB) continuity.HistoryStore
	// NewProfileLists builds the library module's per-profile lists (refactor step S-17d): the
	// platform behind the app's AniList platform, the custom lists, favourites, activity log and
	// list imports. nil: the app has no profiles runtime, as in offline mode (mobile/).
	NewProfileLists NewProfileListsFunc
	// NewPlaylists builds the library module's playlist queries on seanime.db (refactor step
	// S-17d). nil: the app has no playlists (mobile/).
	NewPlaylists func(database *db.Database) anime.PlaylistStore
	// NewReleases builds the releases module's services (auto-select, the torrent analysis, the
	// track probe cache; refactor step S-14) on the app's torrent search, metadata provider and
	// an AniList platform. nil: no auto-select or file analysis, so debrid and torrent streams
	// can't start (mobile/).
	NewReleases func(deps ReleasesDeps) releases.Releases
	// NewEpisodeAvailability builds the releases module's episode availability monitor
	// (S-14). nil: episodes get no availability status (mobile/).
	NewEpisodeAvailability NewEpisodeAvailabilityFunc
	// NewPlayback builds the playback module (refactor step S-15): the players and the debrid
	// stream start, on the app's legacy parts they still need. Both servers pass it (internal/host
	// and, through host.MobileConfigOptions, mobile/): the players are not optional. nil (tests
	// only): the app has no players and no debrid client.
	NewPlayback func(deps PlaybackDeps) *PlaybackParts
	// NewExtensions builds the extensions module (refactor step S-18b): the hook manager and the
	// extension repository, on the app's extension folder, websocket events, file cache and
	// extension bank. Every server passes it (internal/host and, through host.MobileConfigOptions, mobile/):
	// the extensions are not optional, so NewApp stops without it.
	NewExtensions func(deps ExtensionsDeps) *ExtensionsParts
}

// ExtensionsDeps are what core gives the extensions module.
type ExtensionsDeps struct {
	Logger         *zerolog.Logger
	ExtensionDir   string
	WSEventManager events.WSEventManagerInterface
	FileCacher     *filecache.Cacher
	// Bus is the server's event bus; the module's extension bank sends its notices through it.
	Bus *eventbus.Bus
}

// ExtensionsParts are the extensions module's parts core uses: the extension repository through
// the module's contract (loading the extensions at startup, the plugins' extension actions, the
// custom source routes) and how core gives the plugin API the app's modules.
type ExtensionsParts struct {
	Repository extension.Repository
	// ExtensionBankRef is the module's extension bank, which core shares with the catalog's
	// platforms, the metadata provider and the torrent repository (refactor step S-18b (c)).
	ExtensionBankRef *util.Ref[extension.UnifiedBank]
	// HookManager is the server's hook manager, which the module creates (refactor step S-18b
	// (d)): core passes it to everything that triggers a plugin hook.
	HookManager hook.Manager
	// SetPluginModules gives the plugin API (the module's plugin app context) the app's modules;
	// only the non-nil ones change. Core calls it as the modules are built and refreshed (it
	// called the package-level plugin.GlobalAppContext before refactor step S-18b).
	SetPluginModules func(modules PluginModules)
	// Module is the extensions module (*extensions.Module), which internal/host adds to its
	// modules once core.App exists (its routes need core.App).
	Module any
}

// PluginModules are the app's modules and actions core gives the plugin API (ExtensionsParts.
// SetPluginModules); internal/host passes them on to the extensions module field by field. A nil
// field leaves the plugin API's value as it is.
type PluginModules struct {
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
	OnRefreshAnilistAnimeCollection func()
	OnRefreshAnilistMangaCollection func()
	// ProfileContext and ProfileContextFor give the profile a plugin acts for (profiles-hook),
	// from the profiles runtime.
	ProfileContext    func() context.Context
	ProfileContextFor func(mediaID int) (ctx context.Context, reason string)
	Auth              PluginAuthActions
	Anilist           PluginAnilistActions
	Settings          PluginSettingsActions
	Extensions        PluginExtensionActions
}

// PluginAuthActions are the AniList login and logout a plugin can ask for (after a prompt).
type PluginAuthActions struct {
	Login  func(token string) error
	Logout func() error
}

// PluginAnilistActions switch the AniList client (after a prompt).
type PluginAnilistActions struct {
	UseOfficialClient func() error
	UseCustomClient   func(config anilistapi.CustomClientConfig) error
}

// PluginSettingsActions run after a plugin saved settings (after a prompt).
type PluginSettingsActions struct {
	OnSaved              func(settings *models.Settings)
	OnMediastreamSaved   func(settings *models.MediastreamSettings)
	OnTorrentstreamSaved func(settings *models.TorrentstreamSettings)
	OnDebridSaved        func(settings *models.DebridSettings)
}

// PluginExtensionActions enable or disable an extension and name it (after a prompt).
type PluginExtensionActions struct {
	SetDisabled func(id string, disabled bool) error
	GetName     func(id string) string
}

// PlaybackDeps are what core gives the playback module: the legacy parts its players and the
// debrid stream start still use.
type PlaybackDeps struct {
	Logger                 *zerolog.Logger
	WSEventManager         events.WSEventManagerInterface
	PlayerWSEventManager   events.WSEventManagerInterface
	Database               *db.Database
	TorrentRepository      *torrent.Repository
	ContinuityManager      continuity.Manager
	MetadataProviderRef    *util.Ref[metadata_provider.Provider]
	PlatformRef            *util.Ref[platform.Platform]
	IsOfflineRef           *util.Ref[bool]
	RefreshAnimeCollection func()
	HMACTokenFunc          func(endpoint string, symbol string) string
	Providers              debrid.ProviderFactory
	// FileCacher keeps the transcoder's media information (refactor step S-15 (d)).
	FileCacher         *filecache.Cacher
	TrackProbeCacheDir string
	// DataDir is the app data folder (the transcoder's fallback folder, #100).
	DataDir  string
	Releases releases.Releases
	// Viewers returns the viewer sessions registry and Lane the relayed playback lane (nil
	// without profiles); the module reads them on every call (refactor step S-15 (d)).
	Viewers func() sessions.Registry
	Lane    func() profiles.PlaybackLane
	// HookManager is the server's hook manager (refactor step S-18b (d)).
	HookManager hook.Manager
	// Bus is the server's event bus (Garceslab Anime: the stream events and "prepare the next
	// episode").
	Bus *eventbus.Bus
}

// PlaybackParts are the playback module's parts core uses: the debrid client through the
// module's contract, the players through the player port (internal/player), setting the debrid
// provider from the debrid settings (a legacy model, so not part of the contract) and stopping
// the media core on shutdown.
type PlaybackParts struct {
	DebridClient  playback.DebridClient
	VideoCore     player.VideoCore
	Coordinator   player.Coordinator
	DirectStreams player.DirectStreams
	// Transcoder is the transcoder (infrastructure/transcoder, was internal/mediastream; S-15 (d)).
	Transcoder               player.Transcoder
	InitializeDebridProvider func(settings *models.DebridSettings) error
	DebridSettings           func() *models.DebridSettings
	Close                    func() error
	// StartPlaylists builds the playlist manager (application/playlist) once the torrent streams
	// exist (refactor step S-15 (d)); it works on its own, on the clients' playlist events.
	StartPlaylists func(deps PlaylistDeps)
	// InstallViewerSessions connects the viewer sessions to the relayed playback lane and to the
	// debrid streams (InstallProfilesRuntime calls it; refactor step S-15 (d)).
	InstallViewerSessions func()
	// Module is the playback module (*playback.Module), which internal/host adds to its modules
	// once core.App exists (its routes need core.App).
	Module any
}

// PlaylistDeps are what the playlist manager needs that core builds after the playback module:
// the torrent streams and the playlist queries (the library module's, nil on mobile/).
type PlaylistDeps struct {
	TorrentstreamRepository *torrentstream.Repository
	Playlists               anime.PlaylistStore
}

// ReleasesDeps are what core gives the releases module: the torrent search, the metadata
// provider and the AniList platform its auto-selects and file analysis use.
type ReleasesDeps struct {
	Logger              *zerolog.Logger
	TorrentRepository   *torrent.Repository
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	PlatformRef         *util.Ref[platform.Platform]
	// HookManager is the server's hook manager (refactor step S-18b (d)).
	HookManager hook.Manager
}

// NewEpisodeAvailabilityFunc builds the episode availability monitor: search answers whether a
// provider has a release of an episode, providerID names the selected provider, onUpdated runs
// when a status changes.
type NewEpisodeAvailabilityFunc func(
	search func(ctx context.Context, providerID string, media *anilist.BaseAnime, episodeNumber int) (bool, error),
	providerID func() (string, bool),
	onUpdated func(),
) EpisodeAvailability

// NewProfileListsFunc builds the per-profile lists on profiles.db, the profiles service (the
// active profiles), the shared anonymous metadata, the anonymous AniList client without the cache
// layer and the AniList transport (for token imports). library.NewProfileLists is one.
type NewProfileListsFunc func(db *sqlitex.DB, svc profiles.Service, meta *metadata.Service, direct anilist.AnilistClient, transport *anilistapi.Transport, logger *zerolog.Logger, hooks hook.Manager) lists.Lists

// SettingsStores are the stores that cache the settings for the whole server. A nil store means
// the database creates its own (mobile/, tests).
type SettingsStores struct {
	App *sharedsettings.Store[models.Settings] // the app settings (db.Database)
	// Debrid and DummyDebrid are the debrid settings and the dummy debrid settings (db.Database;
	// refactor step S-13).
	Debrid      *sharedsettings.Store[models.DebridSettings]
	DummyDebrid *sharedsettings.Store[models.DummyDebridSettings]
	// Mediastream is the transcoding settings (db.Database; refactor step S-15 (d)).
	Mediastream *sharedsettings.Store[models.MediastreamSettings]
}

// NewConfig initializes the config
func NewConfig(options *ConfigOptions, logger *zerolog.Logger) (*Config, error) {
	flags := options.Flags

	logger.Debug().Msg("app: Initializing config")

	definedDataDir := ""

	// Set data dir (flag overrides env var)
	if os.Getenv("SEANIME_DATA_DIR") != "" {
		definedDataDir = os.Getenv("SEANIME_DATA_DIR")
	}

	if flags.DataDir != "" {
		definedDataDir = flags.DataDir
	}

	defaultHost := "127.0.0.1"
	defaultPort := 43211

	// Environment variables override defaults
	if os.Getenv("SEANIME_SERVER_HOST") != "" {
		defaultHost = os.Getenv("SEANIME_SERVER_HOST")
	}
	if os.Getenv("SEANIME_SERVER_PORT") != "" {
		var err error
		defaultPort, err = strconv.Atoi(os.Getenv("SEANIME_SERVER_PORT"))
		if err != nil {
			return nil, fmt.Errorf("invalid SEANIME_SERVER_PORT environment variable: %s", os.Getenv("SEANIME_SERVER_PORT"))
		}
	}

	// Flags override environment variables
	if flags.Host != "" {
		defaultHost = flags.Host
	}
	if flags.Port != 0 {
		defaultPort = flags.Port
	}

	// Initialize the app data directory
	dataDir, configPath, err := initAppDataDir(definedDataDir, logger)
	if err != nil {
		return nil, err
	}

	// Create assets directory if it doesn't exist
	_ = os.MkdirAll(filepath.Join(dataDir, "assets"), 0700)

	// Set Seanime's default custom environment variables
	if err = setDataDirEnv(dataDir); err != nil {
		return nil, err
	}

	// Set temporary directory environment variable to guarantee a writable temp folder
	if err = setTempDirEnv(dataDir); err != nil {
		return nil, err
	}

	// Configure viper
	viper.SetConfigName(constants.ConfigFileName)
	viper.SetConfigType("toml")
	viper.SetConfigFile(configPath)

	// Set default values
	viper.SetDefault("version", constants.Version)
	viper.SetDefault("server.host", defaultHost)
	viper.SetDefault("server.port", defaultPort)
	viper.SetDefault("server.offline", false)
	//viper.SetDefault("server.secureMode", "")
	//viper.SetDefault("server.accessAllowlist", []string{})
	//viper.SetDefault("server.trustedProxies", []string{})
	//viper.SetDefault("server.externalURL", "")
	// Use the binary's directory as the working directory environment variable on macOS
	viper.SetDefault("server.useBinaryPath", true)
	// viper.SetDefault("server.systray", true)
	viper.SetDefault("database.name", "seanime")
	viper.SetDefault("web.assetDir", "$SEANIME_DATA_DIR/assets")
	viper.SetDefault("cache.dir", "$SEANIME_DATA_DIR/cache")
	viper.SetDefault("cache.transcodeDir", "$SEANIME_DATA_DIR/cache/transcode")
	viper.SetDefault("manga.downloadDir", "$SEANIME_DATA_DIR/manga")
	viper.SetDefault("manga.localDir", "$SEANIME_DATA_DIR/manga-local")
	viper.SetDefault("logs.dir", "$SEANIME_DATA_DIR/logs")
	viper.SetDefault("offline.dir", "$SEANIME_DATA_DIR/offline")
	viper.SetDefault("offline.assetDir", "$SEANIME_DATA_DIR/offline/assets")
	viper.SetDefault("extensions.dir", "$SEANIME_DATA_DIR/extensions")
	viper.SetDefault("torrent.dir", "$SEANIME_DATA_DIR/torrent")

	// Create and populate the config file if it doesn't exist
	if err = createConfigFile(configPath); err != nil {
		return nil, err
	}

	// Read the config file
	if err := viper.ReadInConfig(); err != nil {
		return nil, err
	}

	// Check if host or port have been overridden and differ from config file
	existingHost := viper.GetString("server.host")
	existingPort := viper.GetInt("server.port")
	hostChanged := false
	portChanged := false

	if (flags.Host != "" || os.Getenv("SEANIME_SERVER_HOST") != "") && existingHost != defaultHost {
		viper.Set("server.host", defaultHost)
		hostChanged = true
	}
	if (flags.Port != 0 || os.Getenv("SEANIME_SERVER_PORT") != "") && existingPort != defaultPort {
		viper.Set("server.port", defaultPort)
		portChanged = true
	}
	if flags.Password != "" {
		viper.Set("server.password", flags.Password)
		logger.Info().Msg("app: Set server password")
	}
	if flags.DisablePassword {
		viper.Set("server.password", "")
		logger.Info().Msg("app: Disabled server password")
	}

	// Write config if host or port changed
	if hostChanged || portChanged {
		if err := viper.WriteConfig(); err != nil {
			logger.Warn().Err(err).Msg("app: Failed to update config with new host/port")
		} else {
			logger.Info().
				Bool("hostChanged", hostChanged).
				Bool("portChanged", portChanged).
				Str("host", defaultHost).
				Int("port", defaultPort).
				Msg("app: Updated config with new host/port")
		}
	}

	// Unmarshal the config values
	cfg := &Config{}
	if err := viper.Unmarshal(cfg); err != nil {
		return nil, err
	}

	// Update the config if the version has changed
	if err := updateVersion(cfg, options); err != nil {
		return nil, err
	}

	// Before expanding the values, check if we need to override the working directory
	if err = setWorkingDirEnv(cfg.Server.UseBinaryPath); err != nil {
		return nil, err
	}

	// Expand the values, replacing environment variables
	expandEnvironmentValues(cfg)
	cfg.Data.AppDataDir = dataDir
	cfg.Data.WorkingDir = os.Getenv("SEANIME_WORKING_DIR")

	if cfg.Server.Tls.Enabled && (cfg.Server.Tls.CertPath == "" || cfg.Server.Tls.KeyPath == "") {
		viper.SetDefault("server.tls.certPath", "$SEANIME_DATA_DIR/certs/cert.pem")
		viper.SetDefault("server.tls.keyPath", "$SEANIME_DATA_DIR/certs/key.pem")
		_ = viper.WriteConfig()
		_ = viper.ReadInConfig()
		_ = viper.Unmarshal(cfg)
		expandEnvironmentValues(cfg)
	}

	// Check validity of the config
	if err := validateConfig(cfg, logger); err != nil {
		return nil, err
	}

	go loadLogo(options.EmbeddedLogo, dataDir)

	return cfg, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (cfg *Config) GetServerAddr(df ...string) string {
	return fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
}

func (cfg *Config) GetServerURI(df ...string) string {
	scheme := "http"
	if cfg.Server.Tls.Enabled {
		scheme = "https"
	}
	pAddr := fmt.Sprintf("%s://%s", scheme, cfg.GetServerAddr(df...))
	if cfg.Server.Host == "" || cfg.Server.Host == "0.0.0.0" {
		pAddr = fmt.Sprintf(":%d", cfg.Server.Port)
		if len(df) > 0 {
			pAddr = fmt.Sprintf("%s://%s:%d", scheme, df[0], cfg.Server.Port)
		}
	}
	return pAddr
}

func getWorkingDir(useBinaryPath bool) (string, error) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		if dataDir := os.Getenv("SEANIME_DATA_DIR"); dataDir != "" {
			return dataDir, nil
		}
	}

	// Get the working directory
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	binaryDir := ""
	if exe, err := os.Executable(); err == nil {
		if p, err := filepath.EvalSymlinks(exe); err == nil {
			binaryDir = filepath.Dir(p)
			binaryDir = filepath.FromSlash(binaryDir)
		}
	}

	if useBinaryPath && binaryDir != "" {
		return binaryDir, nil
	}

	//// Use the binary's directory as the working directory if needed
	//if useBinaryPath {
	//	exe, err := os.Executable()
	//	if err != nil {
	//		return wd, nil // Fallback to working dir
	//	}
	//	p, err := filepath.EvalSymlinks(exe)
	//	if err != nil {
	//		return wd, nil // Fallback to working dir
	//	}
	//	wd = filepath.Dir(p) // Set the binary's directory as the working directory
	//	return wd, nil
	//}
	return wd, nil
}

func setDataDirEnv(dataDir string) error {
	// Set the data directory environment variable
	if os.Getenv("SEANIME_DATA_DIR") == "" {
		if err := os.Setenv("SEANIME_DATA_DIR", dataDir); err != nil {
			return err
		}
	}

	return nil
}

func setTempDirEnv(dataDir string) error {
	if !util.IsMobile() {
		return nil
	}
	// Set TMPDIR environment variable if it's not set, or if we are on Android (where default is /data/local/tmp which is not writable)
	if os.Getenv("TMPDIR") == "" || runtime.GOOS == "android" {
		tempDir := filepath.Join(dataDir, "temp")
		if err := os.MkdirAll(tempDir, 0700); err != nil {
			return err
		}
		if err := os.Setenv("TMPDIR", tempDir); err != nil {
			return err
		}
	}
	return nil
}

func setWorkingDirEnv(useBinaryPath bool) error {
	// Set the working directory environment variable
	wd, err := getWorkingDir(useBinaryPath)
	if err != nil {
		return err
	}
	if err = os.Setenv("SEANIME_WORKING_DIR", filepath.FromSlash(wd)); err != nil {
		return err
	}

	return nil
}

// validateConfig checks if the config values are valid
func validateConfig(cfg *Config, logger *zerolog.Logger) error {
	if cfg.Server.Host == "" {
		return errInvalidConfigValue("server.host", "cannot be empty")
	}
	if cfg.Server.Port == 0 {
		return errInvalidConfigValue("server.port", "cannot be 0")
	}
	if cfg.Database.Name == "" {
		return errInvalidConfigValue("database.name", "cannot be empty")
	}
	if cfg.Web.AssetDir == "" {
		return errInvalidConfigValue("web.assetDir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Web.AssetDir); err != nil {
		return wrapInvalidConfigValue("web.assetDir", err)
	}

	if cfg.Cache.Dir == "" {
		return errInvalidConfigValue("cache.dir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Cache.Dir); err != nil {
		return wrapInvalidConfigValue("cache.dir", err)
	}

	if cfg.Cache.TranscodeDir == "" {
		return errInvalidConfigValue("cache.transcodeDir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Cache.TranscodeDir); err != nil {
		return wrapInvalidConfigValue("cache.transcodeDir", err)
	}

	if cfg.Logs.Dir == "" {
		return errInvalidConfigValue("logs.dir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Logs.Dir); err != nil {
		return wrapInvalidConfigValue("logs.dir", err)
	}

	if cfg.Manga.DownloadDir == "" {
		return errInvalidConfigValue("manga.downloadDir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Manga.DownloadDir); err != nil {
		return wrapInvalidConfigValue("manga.downloadDir", err)
	}

	if cfg.Manga.LocalDir == "" {
		return errInvalidConfigValue("manga.localDir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Manga.LocalDir); err != nil {
		return wrapInvalidConfigValue("manga.localDir", err)
	}

	if cfg.Extensions.Dir == "" {
		return errInvalidConfigValue("extensions.dir", "cannot be empty")
	}
	if err := checkIsValidPath(cfg.Extensions.Dir); err != nil {
		return wrapInvalidConfigValue("extensions.dir", err)
	}

	if cfg.Server.Tls.Enabled {
		if cfg.Server.Tls.CertPath == "" {
			return errInvalidConfigValue("server.tls.certPath", "cannot be empty when TLS is enabled")
		}
		if err := checkIsValidPath(cfg.Server.Tls.CertPath); err != nil {
			return wrapInvalidConfigValue("server.tls.certPath", err)
		}
		if cfg.Server.Tls.KeyPath == "" {
			return errInvalidConfigValue("server.tls.keyPath", "cannot be empty when TLS is enabled")
		}
		if err := checkIsValidPath(cfg.Server.Tls.KeyPath); err != nil {
			return wrapInvalidConfigValue("server.tls.keyPath", err)
		}
	}

	return nil
}

func checkIsValidPath(path string) error {
	ok := filepath.IsAbs(path)
	if !ok {
		return errors.New("path is not an absolute path")
	}
	return nil
}

// errInvalidConfigValue returns an error for an invalid config value
func errInvalidConfigValue(s string, s2 string) error {
	return fmt.Errorf("invalid config value: \"%s\" %s", s, s2)
}
func wrapInvalidConfigValue(s string, err error) error {
	return fmt.Errorf("invalid config value: \"%s\" %w", s, err)
}

func updateVersion(cfg *Config, opts *ConfigOptions) error {
	defer func() {
		if r := recover(); r != nil {
			// Do nothing
		}
	}()

	if cfg.Version != constants.Version {
		for _, f := range opts.OnVersionChange {
			f(cfg.Version, constants.Version)
		}
		cfg.Version = constants.Version
	}

	viper.Set("version", constants.Version)

	return viper.WriteConfig()
}

func expandEnvironmentValues(cfg *Config) {
	defer func() {
		if r := recover(); r != nil {
			// Do nothing
		}
	}()
	cfg.Web.AssetDir = filepath.FromSlash(os.ExpandEnv(cfg.Web.AssetDir))
	cfg.Cache.Dir = filepath.FromSlash(os.ExpandEnv(cfg.Cache.Dir))
	cfg.Cache.TranscodeDir = filepath.FromSlash(os.ExpandEnv(cfg.Cache.TranscodeDir))
	cfg.Logs.Dir = filepath.FromSlash(os.ExpandEnv(cfg.Logs.Dir))
	cfg.Manga.DownloadDir = filepath.FromSlash(os.ExpandEnv(cfg.Manga.DownloadDir))
	cfg.Manga.LocalDir = filepath.FromSlash(os.ExpandEnv(cfg.Manga.LocalDir))
	cfg.Offline.Dir = filepath.FromSlash(os.ExpandEnv(cfg.Offline.Dir))
	cfg.Offline.AssetDir = filepath.FromSlash(os.ExpandEnv(cfg.Offline.AssetDir))
	cfg.Extensions.Dir = filepath.FromSlash(os.ExpandEnv(cfg.Extensions.Dir))
	cfg.Torrent.Dir = filepath.FromSlash(os.ExpandEnv(cfg.Torrent.Dir))
	cfg.Server.Tls.CertPath = filepath.FromSlash(os.ExpandEnv(cfg.Server.Tls.CertPath))
	cfg.Server.Tls.KeyPath = filepath.FromSlash(os.ExpandEnv(cfg.Server.Tls.KeyPath))
}

// createConfigFile creates a default config file if it doesn't exist
func createConfigFile(configPath string) error {
	_, err := os.Stat(configPath)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
			return err
		}
		if err := viper.WriteConfig(); err != nil {
			return err
		}
	}
	return nil
}

func initAppDataDir(definedDataDir string, logger *zerolog.Logger) (dataDir string, configPath string, err error) {

	// User defined data directory
	if definedDataDir != "" {

		// Expand environment variables
		definedDataDir = filepath.FromSlash(os.ExpandEnv(definedDataDir))

		if !filepath.IsAbs(definedDataDir) {
			return "", "", errors.New("app: Data directory path must be absolute")
		}

		// Replace the default data directory
		dataDir = definedDataDir

		logger.Trace().Str("dataDir", dataDir).Msg("app: Overriding default data directory")
	} else {
		// Default OS data directory
		// windows: %APPDATA%
		// unix: $XDG_CONFIG_HOME or $HOME
		// darwin: $HOME/Library/Application Support
		dataDir, err = os.UserConfigDir()
		if err != nil {
			return "", "", err
		}
		// Get the app directory
		dataDir = filepath.Join(dataDir, "Seanime")
	}

	// Create data dir if it doesn't exist
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return "", "", err
	}

	// Get the config file path
	// Normalize the config file path
	configPath = filepath.FromSlash(filepath.Join(dataDir, constants.ConfigFileName))
	// Normalize the data directory path
	dataDir = filepath.FromSlash(dataDir)

	return
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func loadLogo(embeddedLogo []byte, dataDir string) (err error) {
	defer util.HandlePanicInModuleWithError("core/loadLogo", &err)

	if len(embeddedLogo) == 0 {
		return nil
	}

	logoPath := filepath.Join(dataDir, "seanime-logo.png")
	if _, err = os.Stat(logoPath); os.IsNotExist(err) {
		if err = os.WriteFile(logoPath, embeddedLogo, 0644); err != nil {
			return err
		}
	}
	return nil
}
