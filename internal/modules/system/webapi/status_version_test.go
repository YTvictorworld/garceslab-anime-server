package webapi

import (
	"strings"
	"testing"

	"seanime/internal/constants"

	"github.com/goccy/go-json"
)

// The status response carries Seanime's version (for compatibility checks) and
// Garceslab Anime's own version side by side.
func TestStatusCarriesBothVersions(t *testing.T) {
	data, err := json.Marshal(&Status{Version: constants.Version, GarceslabVersion: constants.GarceslabVersion})
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		`"version":"` + constants.Version + `"`,
		`"garceslabVersion":"` + constants.GarceslabVersion + `"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("status JSON %s does not contain %s", got, want)
		}
	}
}

// Garceslab Anime: clients detect the video converter's playback sessions (#100) from the status
// ("capabilities": {"serverConversion": true}), in the full status and the restricted one,
// without probing a playback route.
func TestStatusCarriesTheServerCapabilities(t *testing.T) {
	h := &Handler{App: statusApp{}}
	for name, st := range map[string]*Status{
		"full":       {Capabilities: serverCapabilities()},
		"restricted": h.newRestrictedStatus(),
	} {
		data, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"capabilities":{"serverConversion":true}`) {
			t.Fatalf("%s status JSON has no conversion capability: %s", name, data)
		}
	}
}

// statusApp is the app the restricted status reads (the rest is never called).
type statusApp struct{ App }

func (statusApp) ServerReady() bool      { return true }
func (statusApp) ServerPassword() string { return "" }
