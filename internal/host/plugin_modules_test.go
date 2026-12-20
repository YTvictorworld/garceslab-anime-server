package host

import (
	"reflect"
	"seanime/internal/core"
	"seanime/internal/events"
	continuity "seanime/internal/modules/library/contracts/continuity"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/player"
	"testing"

	"github.com/stretchr/testify/require"
)

// fillPointersAndFuncs sets every pointer and func field of v (a settable struct) and of its
// nested structs to a non-zero value of its type.
func fillPointersAndFuncs(v reflect.Value) {
	for i := 0; i < v.NumField(); i++ {
		switch f := v.Field(i); f.Kind() {
		case reflect.Struct:
			fillPointersAndFuncs(f)
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		case reflect.Func:
			f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) []reflect.Value { return nil }))
		}
	}
}

// zeroFields lists the fields of v (and of its nested structs) that are zero.
func zeroFields(v reflect.Value, path string) []string {
	var out []string
	for i := 0; i < v.NumField(); i++ {
		name := path + v.Type().Field(i).Name
		if f := v.Field(i); f.Kind() == reflect.Struct {
			out = append(out, zeroFields(f, name+".")...)
		} else if f.IsZero() {
			out = append(out, name)
		}
	}
	return out
}

// Every module and action core gives the plugin API reaches the extensions module's plugin app
// context: host passes core.PluginModules on field by field (refactor step S-18b), so a field
// added to one side and forgotten in pluginModules fails here.
func TestPluginModulesArePassedOnFieldByField(t *testing.T) {
	var c core.PluginModules
	fillPointersAndFuncs(reflect.ValueOf(&c).Elem())
	// Interfaces: a value of a type that implements each one.
	c.WSEventManager = struct{ events.WSEventManagerInterface }{}
	c.DebridClientRepository = struct{ playback.DebridClient }{}
	c.ContinuityManager = struct{ continuity.Manager }{}
	c.MediastreamRepository = struct{ player.Transcoder }{}
	c.VideoCore = struct{ player.VideoCore }{}
	c.MediacoreCoordinator = struct{ player.Coordinator }{}
	c.DirectStreamManager = struct{ player.DirectStreams }{}
	require.Empty(t, zeroFields(reflect.ValueOf(c), ""), "fill every field of core.PluginModules in this test")

	got := zeroFields(reflect.ValueOf(pluginModules(c)), "")
	// The module's own prompt manager, and the auto-select it takes from the torrent streams.
	require.ElementsMatch(t, []string{"PromptManager", "AutoSelect"}, got)
}
