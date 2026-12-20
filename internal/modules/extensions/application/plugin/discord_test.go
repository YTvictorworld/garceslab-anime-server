package plugin

import (
	extension "seanime/internal/modules/extensions/contracts"
	"testing"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Discord rich presence is parked: $discord still exists, so plugins that call it keep loading,
// and every function throws the parked error.
func TestDiscordBindingsThrowParked(t *testing.T) {
	vm := goja.New()
	obj := vm.NewObject()
	logger := zerolog.Nop()
	NewAppContext().(*AppContextImpl).BindDiscordToContextObj(vm, obj, &logger, &extension.Extension{ID: "test"}, nil)
	require.NoError(t, vm.Set("ctx", obj))

	for _, call := range []string{
		`ctx.discord.setMangaActivity({id: 1, title: "x", image: "", chapter: "1"})`,
		`ctx.discord.setAnimeActivity({id: 1, title: "x", image: "", isMovie: false, episodeNumber: 1})`,
		`ctx.discord.updateAnimeActivity(1, 2, false)`,
		`ctx.discord.setLegacyAnimeActivity({id: 1})`,
		`ctx.discord.setCustomActivity({details: "x"})`,
		`ctx.discord.cancelActivity()`,
	} {
		_, err := vm.RunString(call)
		require.Error(t, err, call)
		require.Contains(t, err.Error(), "Discord rich presence: this feature is parked in Garceslab Anime", call)
	}
}
