package plugin

// #272: a plugin's debrid promise is rejected with the provider's error; that error can hold
// the service's URL with the user's API token. The rejection never shows it.

import (
	"errors"
	"testing"
	"time"

	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

const leakToken = "SECRET123"

// leakyDebridProvider fails the account calls with an error that holds the token.
type leakyDebridProvider struct{ debrid.Provider }

var errWithToken = errors.New(`torbox: request failed: Get "https://api.torbox.app/v1/api/torrents/requestdl?token=` + leakToken + `": EOF`)

func (leakyDebridProvider) GetTorrents() ([]*debrid.TorrentItem, error) { return nil, errWithToken }
func (leakyDebridProvider) DeleteTorrent(string) error                  { return errWithToken }

type leakyDebridClient struct{ playback.DebridClient }

func (leakyDebridClient) GetProvider() (debrid.Provider, error) { return leakyDebridProvider{}, nil }

func TestDebridPromisesNeverShowTheProviderToken(t *testing.T) {
	appCtx := NewAppContext().(*AppContextImpl)
	appCtx.SetModulesPartial(AppContextModules{DebridClientRepository: leakyDebridClient{}})
	vm, obj, scheduler := bindTestDebridWithAppContext(t, appCtx, testDebridExtension(nil))
	// The runtime is used on the scheduler's goroutine only, as the plugin runtime does.
	onVM := func(f func()) {
		require.NoError(t, scheduler.Schedule(func() error { f(); return nil }))
	}

	for name, arg := range map[string]string{"getTorrents": "", "deleteTorrent": "1"} {
		var promise *goja.Promise
		onVM(func() {
			debridObj := obj.Get("debrid").ToObject(vm)
			fn, ok := goja.AssertFunction(debridObj.Get(name))
			require.True(t, ok, name)
			ret, err := fn(debridObj, vm.ToValue(arg))
			require.NoError(t, err, name)
			promise = ret.Export().(*goja.Promise)
		})
		var result string
		require.Eventually(t, func() bool {
			rejected := false
			onVM(func() {
				if promise.State() == goja.PromiseStateRejected {
					rejected, result = true, promise.Result().String()
				}
			})
			return rejected
		}, time.Second, 10*time.Millisecond, name)
		require.Contains(t, result, "torbox: request failed", name)
		require.NotContains(t, result, leakToken, "%s: the rejection shows the token", name)
	}
}
