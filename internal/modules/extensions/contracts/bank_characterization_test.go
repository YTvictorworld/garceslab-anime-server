package extension_test

// Characterization test of refactor step S-18b (c), recorded on main before the extension bank
// became an interface whose change notices go through the event bus. The golden file locks what
// the bank's users see: what it holds after each change, and whether each subscriber has a
// pending "added", "removed" or "custom sources changed" notice (a notice only says "something
// changed"; listeners read the bank again, so only whether one is pending matters, not how many).
// Rewrite it only on purpose:
//
//	go test ./<this package> -run Characterization -update-bank-golden
//
// Only the helpers below the golden check know how a bank is built and subscribed to.

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var updateBankGolden = flag.Bool("update-bank-golden", false, "rewrite the bank characterization golden file")

func TestBankCharacterization(t *testing.T) {
	var b strings.Builder
	bank := charNewBank()
	subs := map[string]*charSub{}
	order := []string{}

	subscribe := func(name string) {
		subs[name] = charSubscribe(bank, name)
		order = append(order, name)
	}
	dump := func(step string) {
		fmt.Fprintf(&b, "%s\n", step)
		var ids []string
		bank.Range(func(id string, ext extension.BaseExtension) bool {
			ids = append(ids, fmt.Sprintf("%s(%s,%s)", id, ext.GetType(), ext.GetManifestURI()))
			return true
		})
		sort.Strings(ids)
		fmt.Fprintf(&b, "  bank: %v\n", ids)
		for _, name := range order {
			s := subs[name]
			if s == nil {
				continue
			}
			added, removed, custom := s.pending()
			fmt.Fprintf(&b, "  %s: added=%v removed=%v custom=%v\n", name, added, removed, custom)
		}
	}

	torrent := func(id, uri string) extension.BaseExtension {
		return extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: id, Type: extension.TypeAnimeTorrentProvider, ManifestURI: uri}, nil)
	}
	custom := func(id, uri string) extension.BaseExtension {
		return extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: id, Type: extension.TypeCustomSource, ManifestURI: uri}, nil)
	}
	plugin := func(id, uri string) extension.BaseExtension {
		return extension.NewPluginExtension(&extension.Extension{ID: id, Type: extension.TypePlugin, ManifestURI: uri})
	}

	dump("empty bank")
	subscribe("early")
	dump("subscribed early")

	bank.Set("torrent-a", torrent("torrent-a", "https://example.com/a.json"))
	dump("set torrent-a (external)")

	subscribe("late")
	dump("subscribed late, after torrent-a: nothing pending for late")

	bank.Set("custom-a", custom("custom-a", "https://example.com/c.json"))
	dump("set custom-a (external custom source)")

	bank.Set("torrent-a", torrent("torrent-a", "https://example.com/a2.json"))
	dump("set torrent-a again (replaced)")

	bank.Set("builtin-t", torrent("builtin-t", "builtin"))
	bank.Set("builtin-c", custom("builtin-c", "builtin"))
	bank.Set("plugin-a", plugin("plugin-a", ""))
	bank.Set("builtin-p", plugin("builtin-p", "builtin"))
	dump("set builtin-t, builtin-c, builtin-p (builtin) and plugin-a (no manifest)")

	bank.Delete("missing")
	dump("delete an id the bank doesn't hold: no notice")

	bank.Delete("torrent-a")
	dump("delete torrent-a")

	bank.RemoveExternalExtensions()
	dump("remove external extensions")

	subs["late"].unsubscribe()
	fmt.Fprintf(&b, "late unsubscribed: channels closed=%v\n", subs["late"].closed())
	subs["late"] = nil
	bank.Set("custom-b", custom("custom-b", "https://example.com/b.json"))
	dump("set custom-b after late unsubscribed")
	subs["late"] = nil

	// Typed lookups.
	_, okTorrent := extension.GetExtension[extension.AnimeTorrentProviderExtension](bank, "builtin-t")
	_, okPluginAsTorrent := extension.GetExtension[extension.AnimeTorrentProviderExtension](bank, "plugin-a")
	_, okMissing := extension.GetExtension[extension.AnimeTorrentProviderExtension](bank, "missing")
	fmt.Fprintf(&b, "GetExtension torrent builtin-t=%v plugin-a=%v missing=%v\n", okTorrent, okPluginAsTorrent, okMissing)
	var typed []string
	extension.RangeExtensions(bank, func(id string, ext extension.PluginExtension) bool {
		typed = append(typed, id)
		return true
	})
	sort.Strings(typed)
	fmt.Fprintf(&b, "RangeExtensions plugins: %v\n", typed)
	stopped := 0
	bank.Range(func(string, extension.BaseExtension) bool {
		stopped++
		return false
	})
	fmt.Fprintf(&b, "Range stops when f returns false: visited=%d\n", stopped)
	got, ok := bank.Get("builtin-c")
	fmt.Fprintf(&b, "Get builtin-c ok=%v id=%s\n", ok, got.GetID())

	subs["early"].unsubscribe()
	subs["early"].unsubscribe() // a second unsubscribe is harmless
	fmt.Fprintf(&b, "early unsubscribed twice: channels closed=%v\n", subs["early"].closed())

	path := filepath.Join("testdata", "bank_notifications.golden")
	if *updateBankGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "golden file missing; run with -update-bank-golden on main")
	require.Equal(t, string(want), b.String())
}

// --- how a bank is built and subscribed to (the only part that follows the bank's API) ---

type charSub struct {
	added       <-chan extension.ExtensionAdded
	removed     <-chan extension.ExtensionRemoved
	custom      <-chan extension.CustomSourcesChanged
	unsubscribe func()
}

func charNewBank() extension.UnifiedBank { return extbank.New(eventbus.New(zerolog.Nop())) }

func charSubscribe(b extension.UnifiedBank, name string) *charSub {
	s := b.Subscribe(name)
	return &charSub{
		added:       s.OnExtensionAdded(),
		removed:     s.OnExtensionRemoved(),
		custom:      s.OnCustomSourcesChanged(),
		unsubscribe: s.Unsubscribe,
	}
}

// pending drains each channel and says whether a notice was waiting on it.
func (s *charSub) pending() (added, removed, custom bool) {
	return drained(s.added), drained(s.removed), drained(s.custom)
}

func drained[T any](ch <-chan T) bool {
	got := false
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return got
			}
			got = true
		default:
			return got
		}
	}
}

// closed says whether all three channels are closed.
func (s *charSub) closed() bool {
	return isClosed(s.added) && isClosed(s.removed) && isClosed(s.custom)
}

func isClosed[T any](ch <-chan T) bool {
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return true
			}
		default:
			return false
		}
	}
}
