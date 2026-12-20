package plugin

import (
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

// desktopMediaPlayersFeature is the name in the errors of ctx.playback and ctx.mpv.
const desktopMediaPlayersFeature = "Desktop media players"

// BindPlaybackToContextObj binds 'playback' and 'mpv' to the UI context object. The desktop media
// players, their playback manager and the global manual tracking are parked
// (internal/parked/mediaplayers): the functions still exist, so plugins that call them keep
// loading, but each one throws "Desktop media players: this feature is parked in Garceslab Anime".
func (a *AppContextImpl) BindPlaybackToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = obj.Set("playback", parkedFunctions(vm, desktopMediaPlayersFeature,
		"playUsingMediaPlayer", "streamUsingMediaPlayer", "registerEventListener", "pause", "resume", "seekTo", "cancel",
		"startManualTracking", "syncCurrentProgress", "cancelManualTracking", "getNextEpisode", "playNextEpisode"))
	_ = obj.Set("mpv", parkedFunctions(vm, desktopMediaPlayersFeature,
		"openAndPlay", "onEvent", "getConnection", "stop"))
}
