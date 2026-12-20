package debrid

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestModule opens an app database with the module's table, as internal/host does.
func newTestModule(t *testing.T, dummyEnabled bool) (*Module, *db.Database) {
	t.Helper()
	logger := util.NewLogger()
	database, err := testutil.OpenDatabase(t.TempDir(), "debrid_module_test", logger, sqlitex.OwnedModels{Owner: "debrid", Models: Models()})
	require.NoError(t, err)
	return New(Deps{Logger: logger, Database: database, DummyEnabled: dummyEnabled}), database
}

// NewProvider is the switch that was in the debrid client's InitializeProvider: one adapter per
// name, nothing for an unknown name. Building an adapter makes no request.
func TestNewProviderByName(t *testing.T) {
	m, _ := newTestModule(t, false)
	for _, tt := range []struct{ name, title string }{
		{"torbox", "TorBox"},
		{"realdebrid", "RealDebrid"},
		{"alldebrid", "AllDebrid"},
		{"premiumize", "Premiumize"},
	} {
		p, ok := m.Providers().NewProvider(tt.name)
		require.True(t, ok, tt.name)
		assert.Equal(t, debrid.Settings{ID: tt.name, Name: tt.title}, p.GetSettings())
	}

	for _, name := range []string{"", "nope", "TorBox"} {
		p, ok := m.NewProvider(name)
		assert.False(t, ok, name)
		assert.Nil(t, p, name)
	}
}

// Every call builds a new adapter (a settings change gets a fresh, unauthenticated provider).
func TestNewProviderBuildsANewAdapterEachTime(t *testing.T) {
	m, _ := newTestModule(t, false)
	a, _ := m.NewProvider("torbox")
	b, _ := m.NewProvider("torbox")
	assert.NotSame(t, a, b)
}

// The dummy provider only exists with its feature flag.
func TestNewProviderDummyNeedsItsFeatureFlag(t *testing.T) {
	off, _ := newTestModule(t, false)
	p, ok := off.NewProvider("dummy")
	assert.False(t, ok)
	assert.Nil(t, p)

	on, database := newTestModule(t, true)
	_, err := database.UpsertDummyDebridSettings(&models.DummyDebridSettings{Enabled: false})
	require.NoError(t, err)
	p, ok = on.NewProvider("dummy")
	require.True(t, ok)
	assert.Equal(t, debrid.Settings{ID: "dummy", Name: "Dummy Debrid"}, p.GetSettings())
	// It reads its settings from the app database: disabled there, it refuses to start.
	assert.EqualError(t, p.Authenticate(""), "dummy debrid profile is disabled")
}

// Premiumize gets the transfer hashes kept in the module's table at construction.
func TestNewProviderPremiumizeLoadsTheSavedHashes(t *testing.T) {
	m, _ := newTestModule(t, false)
	require.NoError(t, m.transferHashes.UpsertDebridTransferHash("premiumize", "tr-1", "feed"))

	p, ok := m.NewProvider("premiumize")
	require.True(t, ok)
	// AddTorrent finds the remembered transfer without asking Premiumize (no key, no request).
	id, err := p.AddTorrent(debrid.AddTorrentOptions{InfoHash: "feed"})
	require.NoError(t, err)
	assert.Equal(t, "tr-1", id)
}

func TestModelsAreTheModulesTables(t *testing.T) {
	_, database := newTestModule(t, false)
	assert.True(t, database.Handle().Gorm().Migrator().HasTable("debrid_transfer_hashes"))
	assert.Len(t, Models(), 1)
}
