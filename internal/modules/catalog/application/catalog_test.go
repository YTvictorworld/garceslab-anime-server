package application

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/util"
	"testing"
)

// fakePlatform answers GetAnime; any other method panics (nil embedded interface).
type fakePlatform struct {
	platform.Platform
	anime *anilist.BaseAnime
	err   error
	asked []int
}

func (p *fakePlatform) GetAnime(ctx context.Context, mediaID int) (*anilist.BaseAnime, error) {
	p.asked = append(p.asked, mediaID)
	return p.anime, p.err
}

// The Catalog gives the episode tags what the old handler read from the AniList platform.
// (S-17b: this was internal/host's test of legacyCatalog, the stand-in the Catalog replaced.)
func TestCatalogReadsTheActivePlatform(t *testing.T) {
	malID, releasing := 269, anilist.MediaStatusReleasing
	first := &fakePlatform{anime: &anilist.BaseAnime{IDMal: &malID, Status: &releasing}}
	ref := util.NewRef[platform.Platform](first)
	c := NewCatalog(ref.Get)

	id, status, err := c.MalID(context.Background(), 21)
	if err != nil || id != 269 || status != "RELEASING" {
		t.Fatalf("MalID = %d, %q, %v; want 269, RELEASING, nil", id, status, err)
	}
	if len(first.asked) != 1 || first.asked[0] != 21 {
		t.Fatalf("platform asked for %v, want [21]", first.asked)
	}

	// The platform is read on every call (it changes with the AniList login and offline mode).
	second := &fakePlatform{anime: &anilist.BaseAnime{}}
	ref.Set(second)
	if id, status, err := c.MalID(context.Background(), 22); err != nil || id != 0 || status != "" {
		t.Fatalf("no MAL id and no status: MalID = %d, %q, %v; want 0, \"\", nil", id, status, err)
	}
	if len(second.asked) != 1 {
		t.Fatalf("the new platform wasn't asked")
	}

	ref.Set(&fakePlatform{})
	if id, _, err := c.MalID(context.Background(), 23); err != nil || id != 0 {
		t.Fatalf("anime not found: MalID = %d, %v; want 0, nil", id, err)
	}
	boom := errors.New("AniList is down")
	ref.Set(&fakePlatform{err: boom})
	if _, _, err := c.MalID(context.Background(), 24); !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
}
