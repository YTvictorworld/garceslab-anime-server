package extension

// Repository is what code outside the extensions module uses of the extension repository
// (refactor step S-18b): core loads the external extensions at startup and gives plugins the
// actions that enable, disable and name an extension; the custom source routes find a custom
// source by id. The extension routes are the module's own (its webapi).
type Repository interface {
	// LoadOnlyWrapper runs loadFunc with the loads limited to the extension types in only.
	LoadOnlyWrapper(only []Type, loadFunc func())
	// ReloadExternalExtensions reloads every external extension from the extension folder.
	ReloadExternalExtensions()
	// SetExternalExtensionDisabled disables or enables an installed extension.
	SetExternalExtensionDisabled(id string, disabled bool) error
	// GetExtensionName returns the name plugins show for an extension.
	GetExtensionName(id string) string
	// GetCustomSourceExtensionByID returns the loaded custom source with that id.
	GetCustomSourceExtensionByID(id string) (CustomSourceExtension, bool)
	// Close stops the repository's background update check.
	Close()
}
