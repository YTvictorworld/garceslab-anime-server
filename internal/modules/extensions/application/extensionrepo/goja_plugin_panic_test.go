package extension_repo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): a plugin whose load panics fails with an error. NewGojaPlugin recovered
// the panic and returned nil, nil, nil, so the caller registered a nil plugin as loaded. A plugin
// extension without its manifest makes the load dereference nil.
func TestNewGojaPluginReturnsAnErrorWhenItPanics(t *testing.T) {
	env := newPluginLeakEnv(t)
	opts := DefaultTestPluginOptions()
	opts.ID = "panicking-plugin"
	opts.Payload = `function init() {}`
	ext := newTestPluginExtension(opts)
	ext.Plugin = nil

	var (
		p   *GojaPlugin
		ge  GojaExtension
		err error
	)
	require.NotPanics(t, func() {
		p, ge, err = NewGojaPlugin(ext, ext.Language, env.logger, env.manager, env.ws, env.appContext, func(string) {})
	})
	require.Error(t, err)
	require.Nil(t, p)
	require.Nil(t, ge)
}
