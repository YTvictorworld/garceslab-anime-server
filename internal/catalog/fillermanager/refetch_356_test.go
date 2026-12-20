package fillermanager_test

import (
	"sync"
	"testing"
	"time"

	"seanime/internal/api/filler"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/host/seanimedb"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

// fakeFillerAPI answers every slug with the same filler episodes, after letting the other
// goroutines start (so the re-fetches overlap).
type fakeFillerAPI struct{ episodes []string }

func (f *fakeFillerAPI) Search(filler.SearchOptions) (*filler.SearchResult, error) { return nil, nil }
func (f *fakeFillerAPI) FindFillerData(string) (*filler.Data, error) {
	time.Sleep(5 * time.Millisecond)
	return &filler.Data{FillerEpisodes: f.episodes}, nil
}

// #356: RefetchFillerData changed the cached items in place while the episode lists read them
// (GetFillerEpisodes, IsEpisodeFiller). With go test -race this fails on the code before the fix.
func TestRefetchFillerDataWhileEpisodesAreRead(t *testing.T) {
	database, err := seanimedb.OpenForTests(t.TempDir(), "fillermanager_test", util.NewLogger())
	require.NoError(t, err)
	for id := 1; id <= 5; id++ {
		require.NoError(t, database.InsertMediaFiller("animefillerlist", id, "slug", time.Unix(0, 0), []string{"1"}))
	}
	fm := fillermanager.New(&fillermanager.NewFillerManagerOptions{DB: database, Logger: util.NewLogger()})
	fm.SetFillerAPIForTests(&fakeFillerAPI{episodes: []string{"1", "2"}})

	stop := make(chan struct{})
	var wg sync.WaitGroup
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
				for id := 1; id <= 5; id++ {
					eps, ok := fm.GetFillerEpisodes(id)
					if !ok || len(eps) == 0 {
						t.Errorf("GetFillerEpisodes(%d) = %v, %v", id, eps, ok)
						return
					}
					fm.IsEpisodeFiller(id, 2)
				}
			}
		}()
	}
	for i := 0; i < 5; i++ {
		require.NoError(t, fm.RefetchFillerData())
	}
	close(stop)
	wg.Wait()

	for id := 1; id <= 5; id++ {
		eps, ok := fm.GetFillerEpisodes(id)
		require.True(t, ok)
		require.Equal(t, []string{"1", "2"}, eps, "the re-fetched episodes are saved")
	}
}
