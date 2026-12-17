package application

import (
	"context"
	"seanime/internal/modules/catalog/contracts"
)

// Catalog implements contracts.Catalog from the active AniList platform.
// (S-17b: this was internal/host's legacyCatalog, the stand-in until the catalog module existed.)
type Catalog struct {
	activePlatform ActivePlatform
}

var _ contracts.Catalog = (*Catalog)(nil)

// NewCatalog builds the Catalog. activePlatform is read on every call.
func NewCatalog(activePlatform ActivePlatform) *Catalog {
	return &Catalog{activePlatform: activePlatform}
}

// MalID asks the platform for the anime (cached by the platform). A missing anime or MAL id
// gives 0; a missing status gives "".
func (c *Catalog) MalID(ctx context.Context, mediaID int) (int, string, error) {
	media, err := c.activePlatform().GetAnime(ctx, mediaID)
	if err != nil {
		return 0, "", err
	}
	if media == nil {
		return 0, "", nil
	}
	malID, status := 0, ""
	if media.IDMal != nil {
		malID = *media.IDMal
	}
	if media.Status != nil {
		status = string(*media.Status)
	}
	return malID, status, nil
}
