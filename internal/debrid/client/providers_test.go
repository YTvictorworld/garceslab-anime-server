package debrid_client

// Characterization tests (refactor step S-13): which provider adapter InitializeProvider builds
// for each name in the debrid settings, and how Premiumize's transfer hashes are kept in the app
// database. Only providers whose Authenticate makes no request are built here (TorBox,
// Real-Debrid): no test calls a real debrid service.

import (
	"context"
	"seanime/internal/database/models"
	"seanime/internal/debrid/debrid"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newProviderTestRepository(t *testing.T) *Repository {
	t.Helper()
	logger := util.NewLogger()
	env := testutil.NewTestEnv(t)
	repo := &Repository{
		provider: mo.None[debrid.Provider](),
		logger:   logger,
		db:       env.MustNewDatabase(logger),
		settings: &models.DebridSettings{},
		ctxMap:   result.NewMap[string, context.CancelFunc](),
	}
	t.Cleanup(func() {
		if repo.downloadLoopCancelFunc != nil {
			repo.downloadLoopCancelFunc()
		}
		repo.closeProvider()
	})
	return repo
}

func TestInitializeProviderPicksTheProviderByName(t *testing.T) {
	for _, tt := range []struct{ name, id, title string }{
		{"torbox", "torbox", "TorBox"},
		{"realdebrid", "realdebrid", "RealDebrid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newProviderTestRepository(t)
			settings := &models.DebridSettings{Enabled: true, Provider: tt.name, ApiKey: "test-key"}
			require.NoError(t, repo.InitializeProvider(settings))
			require.True(t, repo.HasProvider())
			provider, err := repo.GetProvider()
			require.NoError(t, err)
			assert.Equal(t, debrid.Settings{ID: tt.id, Name: tt.title}, provider.GetSettings())
			assert.Same(t, settings, repo.GetSettings())
			assert.NotNil(t, repo.downloadLoopCancelFunc, "the download loop runs while a provider is set")
		})
	}
}

func TestInitializeProviderWithoutAProvider(t *testing.T) {
	t.Run("unknown name", func(t *testing.T) {
		repo := newProviderTestRepository(t)
		require.NoError(t, repo.InitializeProvider(&models.DebridSettings{Enabled: true, Provider: "nope"}))
		assert.False(t, repo.HasProvider())
		_, err := repo.GetProvider()
		assert.ErrorIs(t, err, ErrProviderNotSet)
	})
	t.Run("disabled", func(t *testing.T) {
		repo := newProviderTestRepository(t)
		require.NoError(t, repo.InitializeProvider(&models.DebridSettings{Enabled: true, Provider: "torbox"}))
		require.True(t, repo.HasProvider())

		disabled := &models.DebridSettings{Enabled: false, Provider: "torbox"}
		require.NoError(t, repo.InitializeProvider(disabled))
		assert.False(t, repo.HasProvider())
		assert.Same(t, disabled, repo.GetSettings())
	})
}

func TestPremiumizeHashStoreKeepsHashesInTheDatabase(t *testing.T) {
	logger := util.NewLogger()
	env := testutil.NewTestEnv(t)
	database := env.MustNewDatabase(logger)
	store := &premiumizeHashStore{db: database}

	got, err := store.LoadAll()
	require.NoError(t, err)
	assert.Empty(t, got)

	store.Save("tr-1", "aaa")
	store.Save("tr-2", "bbb")
	store.Save("tr-1", "ccc") // the same transfer again replaces its hash
	// Another provider's rows are not Premiumize's.
	require.NoError(t, database.UpsertDebridTransferHash("other", "tr-3", "ddd"))

	got, err = store.LoadAll()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"tr-1": "ccc", "tr-2": "bbb"}, got)

	store.Delete("tr-1")
	got, err = store.LoadAll()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"tr-2": "bbb"}, got)

	rows, err := database.GetDebridTransferHashes("other")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "tr-3", rows[0].TransferID)

}
