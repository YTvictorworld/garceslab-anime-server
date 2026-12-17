package plugin

import (
	"seanime/internal/events"
	"seanime/internal/goja/goja_bindings"
	anime "seanime/internal/library/entries"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/parking"
	gojautil "seanime/internal/util/goja"
	"strconv"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

// BindOnlinestreamToContextObj binds 'onlinestream' to the UI context object
func (a *AppContextImpl) BindOnlinestreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

}

// BindMediastreamToContextObj binds 'mediastream' to the UI context object
func (a *AppContextImpl) BindMediastreamToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

}

// torrentClientsFeature and autoDownloaderFeature are the names in the errors of the
// $torrentClient and $autoDownloader functions.
const (
	torrentClientsFeature = "Torrent clients"
	autoDownloaderFeature = "Auto-downloader"
)

// parkedFunctions sets each name on a new object to a function that throws
// "<feature>: this feature is parked in Garceslab Anime".
func parkedFunctions(vm *goja.Runtime, feature string, names ...string) *goja.Object {
	parked := func(goja.FunctionCall) goja.Value {
		goja_bindings.PanicThrowErrorString(vm, parking.Error(feature).Error())
		return goja.Undefined()
	}
	o := vm.NewObject()
	for _, name := range names {
		_ = o.Set(name, parked)
	}
	return o
}

// BindTorrentClientToContextObj binds 'torrentClient' to the UI context object. The torrent
// clients are parked (internal/parked/torrentclients): the functions still exist, so plugins that
// call them keep loading, but each one throws.
func (a *AppContextImpl) BindTorrentClientToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = obj.Set("torrentClient", parkedFunctions(vm, torrentClientsFeature,
		"getTorrents", "getActiveTorrents", "addMagnets", "removeTorrents", "pauseTorrents", "resumeTorrents", "deselectFiles", "getFiles"))
}

// BindFillerManagerToContextObj binds 'fillerManager' to the UI context object
func (a *AppContextImpl) BindFillerManagerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

	fillerManagerObj := vm.NewObject()
	_ = fillerManagerObj.Set("getFillerEpisodes", func(mediaId int) goja.Value {
		fillerManager, ok := a.fillerManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "fillerManager not set")
		}
		fillerEpisodes, ok := fillerManager.GetFillerEpisodes(mediaId)
		if !ok {
			return goja.Undefined()
		}
		return vm.ToValue(fillerEpisodes)
	})

	_ = fillerManagerObj.Set("removeFillerData", func(mediaId int) goja.Value {
		fillerManager, ok := a.fillerManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "fillerManager not set")
		}
		fillerManager.RemoveFillerData(mediaId)
		return goja.Undefined()
	})

	_ = fillerManagerObj.Set("setFillerEpisodes", func(mediaId int, fillerEpisodes []string) goja.Value {
		fillerManager, ok := a.fillerManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "fillerManager not set")
		}
		fillerManager.StoreFillerData("plugin", strconv.Itoa(mediaId), mediaId, fillerEpisodes)
		return goja.Undefined()
	})

	_ = fillerManagerObj.Set("isEpisodeFiller", func(mediaId int, episodeNumber int) goja.Value {
		fillerManager, ok := a.fillerManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "fillerManager not set")
		}
		return vm.ToValue(fillerManager.IsEpisodeFiller(mediaId, episodeNumber))
	})

	_ = fillerManagerObj.Set("hydrateFillerData", func(e *anime.Entry) goja.Value {
		fillerManager, ok := a.fillerManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "fillerManager not set")
		}
		fillerManager.HydrateFillerData(e)
		return goja.Undefined()
	})

	// Online streaming is parked (internal/parked/onlinestream): the function stays for plugins and
	// throws.
	_ = fillerManagerObj.Set("hydrateOnlinestreamFillerData", func(goja.FunctionCall) goja.Value {
		goja_bindings.PanicThrowErrorString(vm, parking.Error("Online streaming").Error())
		return goja.Undefined()
	})

	_ = obj.Set("fillerManager", fillerManagerObj)

}

// BindAutoDownloaderToContextObj binds 'autoDownloader' to the UI context object. The
// auto-downloader is parked (internal/parked/autodownloader): the functions still exist, so plugins
// that call them keep loading, but each one throws.
func (a *AppContextImpl) BindAutoDownloaderToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = obj.Set("autoDownloader", parkedFunctions(vm, autoDownloaderFeature,
		"run", "runCheck", "getSimulationResults", "clearSimulationResults", "getSettings", "isEnabled", "runNow"))
}

// BindAutoScannerToContextObj binds 'autoScanner' to the UI context object
func (a *AppContextImpl) BindAutoScannerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

	autoScannerObj := vm.NewObject()
	_ = autoScannerObj.Set("notify", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		autoScanner.Notify()
		return goja.Undefined()
	})
	_ = autoScannerObj.Set("runNow", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		autoScanner.RunNow()
		return goja.Undefined()
	})
	_ = autoScannerObj.Set("isEnabled", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		return vm.ToValue(autoScanner.IsEnabled())
	})
	_ = autoScannerObj.Set("isWaiting", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		return vm.ToValue(autoScanner.IsWaiting())
	})
	_ = autoScannerObj.Set("isScanning", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		return vm.ToValue(autoScanner.IsScanning())
	})
	_ = autoScannerObj.Set("getWaitTimeMs", func() goja.Value {
		autoScanner, ok := a.autoScanner.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "autoScanner not set")
		}
		return vm.ToValue(autoScanner.GetWaitTime().Milliseconds())
	})
	_ = obj.Set("autoScanner", autoScannerObj)

}

// BindFileCacherToContextObj binds 'fileCacher' to the UI context object
func (a *AppContextImpl) BindFileCacherToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

}

// BindExternalPlayerLinkToContextObj binds 'externalPlayerLink' to the UI context object
func (a *AppContextImpl) BindExternalPlayerLinkToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {

	externalPlayerLinkObj := vm.NewObject()
	_ = externalPlayerLinkObj.Set("open", func(url string, mediaId int, episodeNumber int, mediaTitle string) goja.Value {
		wsEventManager, ok := a.wsEventManager.Get()
		if !ok {
			goja_bindings.PanicThrowErrorString(vm, "wsEventManager not set")
		}
		// Send the external player link
		wsEventManager.SendEvent(events.ExternalPlayerOpenURL, struct {
			Url           string `json:"url"`
			MediaId       int    `json:"mediaId"`
			EpisodeNumber int    `json:"episodeNumber"`
			MediaTitle    string `json:"mediaTitle"`
		}{
			Url:           url,
			MediaId:       mediaId,
			EpisodeNumber: episodeNumber,
			MediaTitle:    mediaTitle,
		})
		return goja.Undefined()
	})
	_ = obj.Set("externalPlayerLink", externalPlayerLinkObj)
}
