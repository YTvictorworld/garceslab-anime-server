package debrid

// ProviderFactory builds the debrid module's provider adapters (refactor step S-13). The debrid
// client asks it for a new provider each time the debrid settings change; internal/host builds it
// from the module (module.go) and passes it in.
type ProviderFactory interface {
	// NewProvider returns a new, not yet authenticated provider for name, the debrid settings'
	// Provider ("torbox", "realdebrid", "alldebrid", "premiumize" or "dummy"). It returns false
	// for an unknown name, and for "dummy" while the dummy provider's feature flag is off.
	NewProvider(name string) (Provider, bool)
}
