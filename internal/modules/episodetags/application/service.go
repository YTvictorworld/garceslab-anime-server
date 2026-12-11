package application

import (
	"context"
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/modules/episodetags/domain"
)

// Service answers the tags of an AniList anime: it asks the catalog for the anime's
// MyAnimeList id and status, then the Manager for the tags.
type Service struct {
	catalog Catalog
	// manager is nil when the feature is disabled.
	manager *Manager
}

var _ contracts.Service = (*Service)(nil)

// NewService returns the service; manager is nil when the feature is disabled.
func NewService(catalog Catalog, manager *Manager) *Service {
	return &Service{catalog: catalog, manager: manager}
}

// ForMedia implements contracts.Service. Any failure means "no tags", never an error.
func (s *Service) ForMedia(ctx context.Context, mediaID int) contracts.Response {
	if s == nil || s.manager == nil {
		return unavailable()
	}
	malID, status, err := s.catalog.MalID(ctx, mediaID)
	if err != nil || malID <= 0 {
		return unavailable()
	}
	return s.manager.Get(malID, domain.Airing(status))
}
