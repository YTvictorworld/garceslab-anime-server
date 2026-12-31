package torrentstream

import (
	"context"
	"seanime/internal/database/models"
	profiles "seanime/internal/modules/profiles/contracts"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
)

// #101: a torrent stream looks for the preferred resolution of the profile it is for (the
// relayed stream's owner); without one, the server's.
func TestTorrentStreamUsesTheProfilesResolution(t *testing.T) {
	r := &Repository{settings: mo.Some(Settings{TorrentstreamSettings: models.TorrentstreamSettings{PreferredResolution: "1080"}})}
	ana := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 5})
	assert.Equal(t, "1080", r.preferredResolution(ana), "no hook: the server's")

	r.SetStreamResolution(func(ctx context.Context) (string, bool) {
		if profiles.IDFromContext(ctx) == 5 {
			return "720", true
		}
		return "", false
	})
	assert.Equal(t, "720", r.preferredResolution(ana))
	assert.Equal(t, "1080", r.preferredResolution(context.Background()), "a profile without one: the server's")

	r.SetStreamResolution(nil)
	assert.Equal(t, "1080", r.preferredResolution(ana))
	assert.Equal(t, "", (&Repository{}).preferredResolution(ana), "no settings: the highest")
}
