package extension

// UnifiedBank holds the loaded extensions (providers, custom sources, plugins), shared by the
// whole server, and tells subscribers when one is added or removed.
//
// Since refactor step S-18b (c) it is an interface: the extensions module implements it
// (application/bank) and sends the change notices through the server's event bus
// (internal/shared/eventbus), with that bus's written delivery rules. A notice only says
// "something changed": a subscriber reads the bank again when one arrives, so a notice that
// replaces an unread one loses nothing.
type UnifiedBank interface {
	// Set adds or replaces the extension under id. Every subscriber there is when Set returns has
	// an ExtensionAdded notice (and a CustomSourcesChanged one for a custom source).
	Set(id string, ext BaseExtension)
	// Get returns the extension under id.
	Get(id string) (BaseExtension, bool)
	// Delete removes the extension under id, if there is one; then every subscriber has an
	// ExtensionRemoved notice (and a CustomSourcesChanged one for a custom source).
	Delete(id string)
	// Range calls f for each extension until f returns false. It works on the ids there are when
	// it starts, so f may call Set or Delete: it skips ids deleted meanwhile and doesn't visit ids
	// added meanwhile.
	Range(f func(id string, ext BaseExtension) bool)
	// RemoveExternalExtensions deletes every extension that isn't built in (manifest URI
	// "builtin").
	RemoveExternalExtensions()
	// Subscribe starts receiving the given notices (all of them when none is given) of changes
	// made from now on. name says who subscribes, for the logs.
	Subscribe(name string, notices ...BankNotice) BankSubscriber
}

// BankNotice is a kind of change notice of the bank.
type BankNotice int

const (
	// NoticeExtensionAdded: an extension was added or replaced (ExtensionAdded).
	NoticeExtensionAdded BankNotice = iota + 1
	// NoticeExtensionRemoved: an extension was removed (ExtensionRemoved).
	NoticeExtensionRemoved
	// NoticeCustomSourcesChanged: a custom source was added, replaced or removed
	// (CustomSourcesChanged).
	NoticeCustomSourcesChanged
)

// BankSubscriber receives the bank's change notices. Each channel holds at most one notice that
// hasn't been read (a newer one replaces it). The channel of a notice the subscriber didn't ask
// for is nil. The channels are closed by Unsubscribe, and when the server's event bus closes on
// shutdown.
type BankSubscriber interface {
	OnExtensionAdded() <-chan ExtensionAdded
	OnExtensionRemoved() <-chan ExtensionRemoved
	OnCustomSourcesChanged() <-chan CustomSourcesChanged
	// Unsubscribe stops the notices and closes the channels. It can be called more than once.
	Unsubscribe()
}

// ExtensionAdded says that the extension ID (of type Type) was added to the bank or replaced.
type ExtensionAdded struct {
	ID   string
	Type Type
}

// ExtensionRemoved says that the extension ID (of type Type) was removed from the bank.
type ExtensionRemoved struct {
	ID   string
	Type Type
}

// CustomSourcesChanged says that the custom source ID was added, replaced or removed.
type CustomSourcesChanged struct {
	ID string
}

// GetExtension returns the extension under id if it is a T.
func GetExtension[T BaseExtension](bank UnifiedBank, id string) (ret T, ok bool) {
	ext, ok := bank.Get(id)
	if !ok {
		return
	}

	ret, ok = ext.(T)
	return
}

// RangeExtensions calls f for each extension that is a T, until f returns false (see
// UnifiedBank.Range).
func RangeExtensions[T BaseExtension](bank UnifiedBank, f func(id string, ext T) bool) {
	bank.Range(func(id string, ext BaseExtension) bool {
		if typedExt, ok := ext.(T); ok {
			return f(id, typedExt)
		}
		return true
	})
}
