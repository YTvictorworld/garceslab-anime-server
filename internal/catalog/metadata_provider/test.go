package metadata_provider

import (
	"seanime/internal/database/db"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"
)

// NewTestProvider returns a provider for tests, reading custom sources from bank (since refactor
// step S-18b (c) the bank is the extensions module's, so tests pass one in:
// bank.NewStandalone() of internal/modules/extensions/application/bank).
func NewTestProvider(t *testing.T, db *db.Database, bank extension.UnifiedBank) Provider {
	t.Helper()

	return NewTestProviderWithEnv(testutil.NewTestEnv(t), db, bank)
}

func NewTestProviderWithEnv(env *testutil.TestEnv, db *db.Database, bank extension.UnifiedBank) Provider {
	return NewProvider(&NewProviderImplOptions{
		Logger:           env.Logger(),
		FileCacher:       env.NewCacher("metadata-provider"),
		Database:         db,
		ExtensionBankRef: util.NewRef(bank),
	})
}
