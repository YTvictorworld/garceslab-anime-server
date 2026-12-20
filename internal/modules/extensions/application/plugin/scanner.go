package plugin

import (
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

// BindScannerToContextObj binds 'scanner' to the UI context object. The local library scanner is
// parked (internal/parked/scanner, S-16b): ctx.scanner.scan throws the parked error.
func (a *AppContextImpl) BindScannerToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, _ *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = obj.Set("scanner", parkedFunctions(vm, scannerFeature, "scan"))
}
