package plugin

import (
	"errors"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/events"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/releases/localfile"
	"seanime/internal/user"
	"seanime/internal/util"
	"time"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

type Database struct {
	ctx    *AppContextImpl
	logger *zerolog.Logger
	ext    *extension.Extension
}

// BindDatabase binds the database module to the Goja runtime.
// Permissions needed: databases
func (a *AppContextImpl) BindDatabase(vm *goja.Runtime, logger *zerolog.Logger, ext *extension.Extension) {
	dbLogger := logger.With().Str("id", ext.ID).Logger()
	db := &Database{
		ctx:    a,
		logger: &dbLogger,
		ext:    ext,
	}
	dbObj := vm.NewObject()

	// Local files
	localFilesObj := vm.NewObject()
	_ = localFilesObj.Set("getAll", db.getAllLocalFiles)
	_ = localFilesObj.Set("findBy", db.findLocalFilesBy)
	_ = localFilesObj.Set("save", db.saveLocalFiles)
	_ = localFilesObj.Set("insert", db.insertLocalFiles)
	_ = dbObj.Set("localFiles", localFilesObj)

	// Anilist
	anilistObj := vm.NewObject()
	_ = anilistObj.Set("getToken", db.getAnilistToken)
	_ = anilistObj.Set("getUsername", db.getAnilistUsername)
	_ = anilistObj.Set("getAvatarUrl", db.getAnilistAvatarURL)
	_ = dbObj.Set("anilist", anilistObj)

	// The auto-downloader is parked (internal/parked/autodownloader): its rules, profiles and
	// queued items objects still exist, so plugins that use them keep loading, but each function
	// throws.
	_ = dbObj.Set("autoDownloaderRules", parkedFunctions(vm, autoDownloaderFeature, "getAll", "get", "getByMediaId", "update", "insert", "remove"))
	_ = dbObj.Set("autoDownloaderProfiles", parkedFunctions(vm, autoDownloaderFeature, "getAll", "get", "update", "insert", "remove"))
	_ = dbObj.Set("autoDownloaderItems", parkedFunctions(vm, autoDownloaderFeature, "getAll", "get", "getByMediaId", "insert", "remove"))

	// Silenced media entries
	silencedMediaEntriesObj := vm.NewObject()
	_ = silencedMediaEntriesObj.Set("getAllIds", db.getAllSilencedMediaEntryIds)
	_ = silencedMediaEntriesObj.Set("isSilenced", db.isSilenced)
	_ = silencedMediaEntriesObj.Set("setSilenced", db.setSilenced)
	_ = dbObj.Set("silencedMediaEntries", silencedMediaEntriesObj)

	// Media fillers
	mediaFillersObj := vm.NewObject()
	_ = mediaFillersObj.Set("getAll", db.getAllMediaFillers)
	_ = mediaFillersObj.Set("get", db.getMediaFiller)
	_ = mediaFillersObj.Set("insert", db.insertMediaFiller)
	_ = mediaFillersObj.Set("remove", db.deleteMediaFiller)
	_ = dbObj.Set("mediaFillers", mediaFillersObj)

	_ = vm.Set("$database", dbObj)
}

func (d *Database) getAllLocalFiles() ([]*localfile.LocalFile, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	files, _, err := db_bridge.GetLocalFiles(db)
	if err != nil {
		return nil, err
	}

	return files, nil
}

func (d *Database) findLocalFilesBy(filterFn func(*localfile.LocalFile) bool) ([]*localfile.LocalFile, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	files, _, err := db_bridge.GetLocalFiles(db)
	if err != nil {
		return nil, err
	}

	filteredFiles := make([]*localfile.LocalFile, 0)
	for _, file := range files {
		if filterFn(file) {
			filteredFiles = append(filteredFiles, file)
		}
	}
	return filteredFiles, nil
}

func (d *Database) saveLocalFiles(filesToSave []*localfile.LocalFile) error {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return errors.New("database not initialized")
	}

	lfs, lfsId, err := db_bridge.GetLocalFiles(db)
	if err != nil {
		return err
	}

	filesToSaveMap := make(map[string]*localfile.LocalFile)
	for _, file := range filesToSave {
		filesToSaveMap[util.NormalizePath(file.Path)] = file
	}

	for i := range lfs {
		if fileToSave, ok := filesToSaveMap[util.NormalizePath(lfs[i].Path)]; !ok {
			lfs[i] = fileToSave
		}
	}

	_, err = db_bridge.SaveLocalFiles(db, lfsId, lfs)
	if err != nil {
		return err
	}

	ws, ok := d.ctx.mods().wsEventManager.Get()
	if ok {
		ws.SendEvent(events.InvalidateQueries, []string{events.GetLocalFilesEndpoint, events.GetAnimeEntryEndpoint, events.GetLibraryCollectionEndpoint, events.GetMissingEpisodesEndpoint})
	}

	return nil
}

func (d *Database) insertLocalFiles(files []*localfile.LocalFile) ([]*localfile.LocalFile, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	lfs, err := db_bridge.InsertLocalFiles(db, files)
	if err != nil {
		return nil, err
	}

	ws, ok := d.ctx.mods().wsEventManager.Get()
	if ok {
		ws.SendEvent(events.InvalidateQueries, []string{events.GetLocalFilesEndpoint, events.GetAnimeEntryEndpoint, events.GetLibraryCollectionEndpoint, events.GetMissingEpisodesEndpoint})
	}

	return lfs, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (d *Database) getAnilistToken() (string, error) {
	if d.ext.Plugin == nil || len(d.ext.Plugin.Permissions.Scopes) == 0 {
		return "", errors.New("permission denied")
	}
	if !util.Contains(d.ext.Plugin.Permissions.Scopes, extension.PluginPermissionAnilistToken) {
		return "", errors.New("permission denied")
	}
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return "", errors.New("database not initialized")
	}
	return db.GetAnilistToken(), nil
}

func (d *Database) getAnilistUsername() (string, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return "", errors.New("database not initialized")
	}

	acc, err := db.GetAccount()
	if err != nil {
		return "", nil
	}

	return acc.Username, nil
}

func (d *Database) getAnilistAvatarURL() (string, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return "", errors.New("database not initialized")
	}

	acc, err := db.GetAccount()
	if err != nil {
		return "", nil
	}

	currentUser, err := user.NewUser(acc)
	if err != nil {
		return "", err
	}
	if currentUser.Viewer.Avatar == nil || currentUser.Viewer.Avatar.Large == nil {
		return "", nil
	}

	return *currentUser.Viewer.Avatar.Large, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (d *Database) getAllSilencedMediaEntryIds() ([]int, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	ids, err := db.GetSilencedMediaEntryIds()
	if err != nil {
		return nil, err
	}

	return ids, nil
}

func (d *Database) isSilenced(mediaId int) (bool, error) {
	database, ok := d.ctx.mods().database.Get()
	if !ok {
		return false, errors.New("database not initialized")
	}

	entry, err := database.GetSilencedMediaEntry(uint(mediaId))
	if err != nil {
		if db.IsRecordNotFound(err) {
			return false, nil
		}
		return false, err
	}

	return entry != nil, nil
}

func (d *Database) setSilenced(mediaId int, silenced bool) error {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return errors.New("database not initialized")
	}

	if silenced {
		err := db.InsertSilencedMediaEntry(uint(mediaId))
		if err != nil {
			return nil
		}
	} else {
		err := db.DeleteSilencedMediaEntry(uint(mediaId))
		if err != nil {
			return nil
		}
	}

	ws, ok := d.ctx.mods().wsEventManager.Get()
	if ok {
		ws.SendEvent(events.InvalidateQueries, []string{events.GetAnimeEntrySilenceStatusEndpoint})
	}

	return nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (d *Database) getAllMediaFillers() (map[int]*db.MediaFillerItem, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	fillers, err := db.GetCachedMediaFillers()
	if err != nil {
		return nil, err
	}

	return fillers, nil
}

func (d *Database) getMediaFiller(mediaId int) (*db.MediaFillerItem, error) {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return nil, errors.New("database not initialized")
	}

	filler, ok := db.GetMediaFillerItem(mediaId)
	if !ok {
		return nil, nil
	}

	return filler, nil
}

func (d *Database) insertMediaFiller(provider string, mediaId int, slug string, fillerEpisodes []string) error {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return errors.New("database not initialized")
	}

	err := db.InsertMediaFiller(provider, mediaId, slug, time.Now(), fillerEpisodes)
	if err != nil {
		return err
	}

	ws, ok := d.ctx.mods().wsEventManager.Get()
	if ok {
		ws.SendEvent(events.InvalidateQueries, []string{events.GetAnimeEntryEndpoint})
	}

	return nil
}

func (d *Database) deleteMediaFiller(mediaId int) error {
	db, ok := d.ctx.mods().database.Get()
	if !ok {
		return errors.New("database not initialized")
	}

	err := db.DeleteMediaFiller(mediaId)
	if err != nil {
		return err
	}

	ws, ok := d.ctx.mods().wsEventManager.Get()
	if ok {
		ws.SendEvent(events.InvalidateQueries, []string{events.GetAnimeEntryEndpoint})
	}

	return nil
}
