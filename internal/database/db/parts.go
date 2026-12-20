package db

import (
	"seanime/internal/database/models"
	catalog "seanime/internal/modules/catalog/contracts"
	"seanime/internal/modules/catalog/contracts/anime"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"time"

	sharedsettings "seanime/internal/shared/settings"
)

// The parts of the app database: each is the table code of the module that owns the tables
// (internal/archtest/table_owners.txt), in that module's infrastructure (refactor step S-19 (c)).
// internal/host builds them through the modules and passes them to New in Parts; the Database
// has their methods, so the legacy code calls them as before.

// AppSettings is the settings module's part: the app settings and the theme
// (internal/modules/settings/infrastructure/sqlite).
type AppSettings interface {
	SettingsStore() *sharedsettings.Store[models.Settings]
	UpsertSettings(settings *models.Settings) (*models.Settings, error)
	GetSettings() (*models.Settings, error)
	UpsertNakamaSettings(nakamaSettings *models.NakamaSettings) (*models.NakamaSettings, error)
	GetLibraryPathFromSettings() (string, error)
	GetAdditionalLibraryPathsFromSettings() ([]string, error)
	GetAllLibraryPathsFromSettings() ([]string, error)
	AllLibraryPathsFromSettings(settings *models.Settings) *[]string
	AutoUpdateProgressIsEnabled() (bool, error)
	GetTheme() (*models.Theme, error)
	GetThemeCopy() (*models.Theme, error)
	UpsertTheme(settings *models.Theme) (*models.Theme, error)
}

// CatalogTables is the catalog module's part: the AniList and MyAnimeList accounts, the filler
// episodes, the custom source collections and the metadata parents
// (internal/modules/catalog/infrastructure/sqlite).
type CatalogTables interface {
	UpsertAccount(acc *models.Account) (*models.Account, error)
	GetAccount() (*models.Account, error)
	GetAnilistToken() string
	GetMalInfo() (*models.Mal, error)
	UpsertMalInfo(info *models.Mal) (*models.Mal, error)
	InsertMalInfo(info *models.Mal) (*models.Mal, error)
	DeleteMalInfo() error
	GetCachedMediaFillers() (map[int]*MediaFillerItem, error)
	GetMediaFillerItem(mediaId int) (*MediaFillerItem, bool)
	InsertMediaFiller(provider string, mediaId int, slug string, lastFetchedAt time.Time, fillerEpisodes []string) error
	SaveMediaFillerItems(items []*MediaFillerItem) error
	DeleteMediaFiller(mediaId int) error
	GetMediaMetadataParent(mId int) (*models.MediaMetadataParent, error)
	InsertMediaMetadataParent(m models.MediaMetadataParent) (*models.MediaMetadataParent, error)
	DeleteMediaMetadataParent(mId int) error
	GetCustomSourceCollection(extId string, collectionType string) (*models.CustomSourceCollection, bool)
	GetCustomSourceCollections(collectionType string) ([]*models.CustomSourceCollection, bool)
	SaveCustomSourceCollection(extId string, collectionType string, value []byte) error
	DeleteAllCustomSourceCollections() error
}

// LibraryTables is the library module's part: the local files and the silenced media entries
// (internal/modules/library/infrastructure/sqlite).
type LibraryTables interface {
	TrimLocalFileEntries()
	GetLatestLocalFiles() (*models.LocalFiles, error)
	UpsertLocalFiles(lfs *models.LocalFiles) (*models.LocalFiles, error)
	InsertLocalFiles(lfs *models.LocalFiles) (*models.LocalFiles, error)
	GetSilencedMediaEntries() ([]*models.SilencedMediaEntry, error)
	GetSilencedMediaEntryIds() ([]int, error)
	GetSilencedMediaEntry(mId uint) (*models.SilencedMediaEntry, error)
	InsertSilencedMediaEntry(mId uint) error
	DeleteSilencedMediaEntry(id uint) error
}

// ReleasesTables is the releases module's part: the server's auto-select profile
// (internal/modules/releases/infrastructure/sqlite).
type ReleasesTables interface {
	GetGlobalAutoSelectProfile() (*anime.AutoSelectProfile, error)
	SaveAutoSelectProfile(profile *anime.AutoSelectProfile) error
	DeleteAutoSelectProfile() error
}

// DebridTables is the debrid module's part: the debrid settings, the dummy provider's settings
// and the debrid torrent items (internal/modules/debrid/infrastructure/sqlite).
type DebridTables interface {
	DebridSettingsStore() *sharedsettings.Store[models.DebridSettings]
	DummyDebridSettingsStore() *sharedsettings.Store[models.DummyDebridSettings]
	SaveDebridSettingsKeepingKey(settings *models.DebridSettings) (*models.DebridSettings, error)
	UpsertDebridSettings(settings *models.DebridSettings) (*models.DebridSettings, error)
	GetDebridSettings() (*models.DebridSettings, bool)
	UpsertDummyDebridSettings(settings *models.DummyDebridSettings) (*models.DummyDebridSettings, error)
	GetDummyDebridSettings() (*models.DummyDebridSettings, bool)
	GetDebridTorrentItems() ([]*models.DebridTorrentItem, error)
	GetDebridTorrentItemByDbId(dbId uint) (*models.DebridTorrentItem, error)
	GetDebridTorrentItemByTorrentItemId(tId string) (*models.DebridTorrentItem, error)
	InsertDebridTorrentItem(item *models.DebridTorrentItem) error
	UpsertDebridTorrentItem(item *models.DebridTorrentItem) error
	DeleteDebridTorrentItemByDbId(dbId uint) error
	DeleteDebridTorrentItemByTorrentItemId(tId string) error
	UpdateDebridTorrentItemByDbId(dbId uint, item *models.DebridTorrentItem) error
}

// PlaybackTables is the playback module's part: the transcoding settings and the torrent
// streaming settings and history (internal/modules/playback/infrastructure/sqlite).
type PlaybackTables interface {
	MediastreamSettingsStore() *sharedsettings.Store[models.MediastreamSettings]
	UpsertMediastreamSettings(settings *models.MediastreamSettings) (*models.MediastreamSettings, error)
	GetMediastreamSettings() (*models.MediastreamSettings, bool)
	ReplaceCachedMediastreamSettings(prev, next *models.MediastreamSettings)
	UpsertTorrentstreamSettings(settings *models.TorrentstreamSettings) (*models.TorrentstreamSettings, error)
	GetTorrentstreamSettings() (*models.TorrentstreamSettings, bool)
	GetTorrentstreamHistory(mId int) (*hibiketorrent.AnimeTorrent, *hibiketorrent.BatchEpisodeFiles, error)
	InsertTorrentstreamHistory(mId int, torrent *hibiketorrent.AnimeTorrent, files *hibiketorrent.BatchEpisodeFiles) error
	DeleteTorrentstreamHistory(mId int) error
	TrimTorrentstreamHistory()
}

// MediaFillerItem is a media's filler episodes (catalog.MediaFillerItem).
type MediaFillerItem = catalog.MediaFillerItem

// Parts are the modules' parts of the app database (see AppSettings and the others). Every one is
// required.
type Parts struct {
	AppSettings AppSettings
	Catalog     CatalogTables
	Library     LibraryTables
	Releases    ReleasesTables
	Debrid      DebridTables
	Playback    PlaybackTables
}
