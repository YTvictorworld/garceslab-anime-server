package torrent

import (
	"seanime/internal/catalog/metadata_provider"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/eventbus"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util"
	"testing"

	"github.com/rs/zerolog"
)

// Verifies that the repository's listener of extension changes ends when the server's event bus
// closes on shutdown (refactor step S-18b (c): the bank's notices go through the bus, which closes
// the channels). A loop that kept selecting on the closed channels would spin forever.
func TestRepositoryStopsListeningWhenTheBusCloses(t *testing.T) {
	bus := eventbus.New(zerolog.Nop())
	bank := extbank.New(bus)
	base := leakcheck.Baseline(t)

	r := NewRepository(&NewRepositoryOptions{
		Logger:              new(zerolog.Nop()),
		MetadataProviderRef: util.NewRef[metadata_provider.Provider](nil),
		ExtensionBankRef:    util.NewRef[extension.UnifiedBank](bank),
	})
	// The listener still reloads on a change before shutdown.
	bank.Set("demo", extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: "demo", Type: extension.TypeAnimeTorrentProvider}, nil))
	r.OnExtensionReloaded()

	bus.Close()
	leakcheck.Goroutines(t, base)
}
