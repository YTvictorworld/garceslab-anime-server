package plugin

import (
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/parking"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

// discordFeature is the name in the error of the $discord functions.
const discordFeature = "Discord rich presence"

// BindDiscordToContextObj binds 'discord' to the UI context object. Discord rich presence is
// parked (internal/parked/discord): the functions still exist, so plugins that call them keep
// loading, but each one throws "Discord rich presence: this feature is parked in Garceslab Anime".
func (a *AppContextImpl) BindDiscordToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	parked := func(goja.FunctionCall) goja.Value {
		goja_bindings.PanicThrowErrorString(vm, parking.Error(discordFeature).Error())
		return goja.Undefined()
	}
	discordObj := vm.NewObject()
	for _, name := range []string{"setMangaActivity", "setAnimeActivity", "updateAnimeActivity", "setLegacyAnimeActivity", "setCustomActivity", "cancelActivity"} {
		_ = discordObj.Set(name, parked)
	}
	_ = obj.Set("discord", discordObj)
}
