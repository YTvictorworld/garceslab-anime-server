package debrid_client

// Characterization tests (refactor step S-13): which provider adapter InitializeProvider builds
// for each name in the debrid settings (since S-13 with the debrid module's provider factory).
// Only providers whose Authenticate makes no request are built here (TorBox, Real-Debrid): no
// test calls a real debrid service. The Premiumize hash store moved to the module
// (internal/modules/debrid/infrastructure/sqlite).

import (
	"context"
	"seanime/internal/database/models"
	debridmodule "seanime/internal/modules/debrid"
	debrid "seanime/internal/modules/debrid/contracts"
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
	database := env.MustNewDatabase(logger)
	repo := &Repository{
		provider:  mo.None[debrid.Provider](),
		logger:    logger,
		db:        database,
		settings:  &models.DebridSettings{},
		ctxMap:    result.NewMap[string, context.CancelFunc](),
		providers: debridmodule.New(debridmodule.Deps{Logger: logger, Database: database}),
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
