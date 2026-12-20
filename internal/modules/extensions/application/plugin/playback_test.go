package plugin

import (
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// ctx.playback and ctx.mpv keep their functions (plugins that call them keep loading), and each
// one throws the parked error: the desktop media players are parked.
func TestPlaybackFunctionsAreParked(t *testing.T) {
	vm := goja.New()
	obj := vm.NewObject()
	NewAppContext().BindPlaybackToContextObj(vm, obj, nil, nil, nil)
	require.NoError(t, vm.Set("ctx", obj))

	for _, call := range []string{
		"ctx.playback.playUsingMediaPlayer('/x.mkv')",
		"ctx.playback.streamUsingMediaPlayer('t', 'http://x', null, '1')",
		"ctx.playback.registerEventListener(() => {})",
		"ctx.playback.pause()",
		"ctx.playback.resume()",
		"ctx.playback.seekTo(1)",
		"ctx.playback.cancel()",
		"ctx.playback.startManualTracking({mediaId: 1, episodeNumber: 1})",
		"ctx.playback.syncCurrentProgress()",
		"ctx.playback.cancelManualTracking()",
		"ctx.playback.getNextEpisode()",
		"ctx.playback.playNextEpisode()",
		"ctx.mpv.openAndPlay('/x.mkv')",
		"ctx.mpv.onEvent(() => {})",
		"ctx.mpv.getConnection()",
		"ctx.mpv.stop()",
	} {
		_, err := vm.RunString(call)
		require.Error(t, err, call)
		require.Contains(t, err.Error(), "Desktop media players: this feature is parked in Garceslab Anime", call)
	}
}
