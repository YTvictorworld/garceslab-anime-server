package debridstream

import (
	"context"
	"sync"
	"testing"

	"seanime/internal/database/models"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/util"
	"seanime/internal/util/result"

	"github.com/samber/mo"
)

// A settings save replaces the provider and the settings while background readers (prepare the
// next episode, the subtitle translation's file reads) use them: with -race this test failed
// before they were guarded.
func TestProviderAndSettingsAreSafeToReadDuringASave(t *testing.T) {
	repo := &Repository{provider: mo.None[debrid.Provider](), logger: util.NewLogger(), settings: &models.DebridSettings{},
		ctxMap: result.NewMap[string, context.CancelFunc]()}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = repo.GetSettings()
				_ = repo.HasProvider()
				_, _ = repo.GetProvider()
			}
		}()
	}
	for i := 0; i < 200; i++ {
		_ = repo.InitializeProvider(&models.DebridSettings{Enabled: false})
	}
	close(stop)
	wg.Wait()
}
