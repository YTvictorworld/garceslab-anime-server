package plugin

import (
	"testing"

	"seanime/internal/player"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#386): plugins see a completion's keepProgress (plugin.d.ts declares it).
func TestVideoCoreCompletedEventCarriesKeepProgressToPlugins(t *testing.T) {
	appCtx, _, _ := newVideoCoreTestContext(t)
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	p := &VideoCore{ctx: appCtx, vm: vm}

	for _, keep := range []bool{true, false} {
		value := p.convertEventToJSObject(&player.CompletedEvent{CurrentTime: 1200, Duration: 1440, KeepProgress: keep})
		obj := value.ToObject(vm)
		require.Equal(t, keep, obj.Get("keepProgress").ToBoolean())
		require.Equal(t, int64(1200), obj.Get("currentTime").ToInteger())
	}
}
