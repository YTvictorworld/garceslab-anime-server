package plugin

import (
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// The local library scanner is parked (S-16b): ctx.scanner and ctx.autoScanner keep their
// functions, and each throws the parked error.
func TestScannerFunctionsAreParked(t *testing.T) {
	vm := goja.New()
	obj := vm.NewObject()
	a := NewAppContext()
	a.BindScannerToContextObj(vm, obj, nil, nil, nil)
	a.BindAutoScannerToContextObj(vm, obj, nil, nil, nil)
	require.NoError(t, vm.Set("ctx", obj))

	for _, call := range []string{
		"ctx.scanner.scan({enhanced: true})",
		"ctx.autoScanner.notify()",
		"ctx.autoScanner.runNow()",
		"ctx.autoScanner.isEnabled()",
		"ctx.autoScanner.isWaiting()",
		"ctx.autoScanner.isScanning()",
		"ctx.autoScanner.getWaitTimeMs()",
	} {
		_, err := vm.RunString(call)
		require.Error(t, err, call)
		require.Contains(t, err.Error(), "Local library scanner: this feature is parked in Garceslab Anime", call)
	}
}
