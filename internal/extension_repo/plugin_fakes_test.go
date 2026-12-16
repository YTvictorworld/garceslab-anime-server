package extension_repo

import (
	"context"
	"fmt"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/testutil/anilistfixture"

	"github.com/gqlgo/gqlgenc/clientv2"
)

// The plugin tests run offline, in CI and locally. The AniList fixtures the fixture client reads
// (test/testdata/*.json) are kept out of git, so the plugin tests use these in-memory fakes for
// the few AniList and metadata calls they make. Nothing here talks to the network.

// pluginTestMedia is the media the plugin tests ask for: 178022 and 177709 fire the
// onGetAnime hooks, 21 is the anime the UI tests read.
var pluginTestMedia = map[int]*anilist.BaseAnime{
	21:     newPluginTestAnime(21, "One Piece"),
	177709: newPluginTestAnime(177709, "Test Anime 177709"),
	178022: newPluginTestAnime(178022, "Test Anime 178022"),
}

func newPluginTestAnime(id int, title string) *anilist.BaseAnime {
	status := anilist.MediaStatusReleasing
	format := anilist.MediaFormatTv
	episodes := 12
	synonym := title + " (synonym)"
	return &anilist.BaseAnime{
		ID:       id,
		Status:   &status,
		Format:   &format,
		Episodes: &episodes,
		Synonyms: []*string{&synonym},
		Title: &anilist.BaseAnime_Title{
			Romaji:        &title,
			English:       &title,
			UserPreferred: &title,
		},
	}
}

// pluginTestAnilistClient answers from pluginTestMedia. Every other call goes to the
// fixture client, which returns an error instead of calling AniList when a fixture is missing.
type pluginTestAnilistClient struct {
	*anilistfixture.FixtureAnilistClient
}

func newPluginTestAnilistClient() *pluginTestAnilistClient {
	return &pluginTestAnilistClient{FixtureAnilistClient: anilistfixture.NewFixtureAnilistClient()}
}

func (c *pluginTestAnilistClient) BaseAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	media, ok := pluginTestMedia[*id]
	if !ok {
		return nil, fmt.Errorf("plugin test: no media %d", *id)
	}
	return &anilist.BaseAnimeByID{Media: media}, nil
}

func (c *pluginTestAnilistClient) AnimeCollection(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	return &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{}}, nil
}

func (c *pluginTestAnilistClient) AnimeCollectionWithRelations(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionWithRelations, error) {
	return &anilist.AnimeCollectionWithRelations{MediaListCollection: &anilist.AnimeCollectionWithRelations_MediaListCollection{}}, nil
}

func (c *pluginTestAnilistClient) ListRecentAnime(_ context.Context, _ *int, _ *int, _ *int, _ *int, _ *bool, _ ...clientv2.RequestInterceptor) (*anilist.ListRecentAnime, error) {
	return &anilist.ListRecentAnime{Page: &anilist.ListRecentAnime_Page{
		AiringSchedules: []*anilist.ListRecentAnime_Page_AiringSchedules{
			{ID: 1, Episode: 3, AiringAt: 1_700_000_000, Media: pluginTestMedia[21]},
		},
		PageInfo: &anilist.ListRecentAnime_Page_PageInfo{},
	}}, nil
}

// pluginTestMetadataProvider is the real metadata provider with GetAnimeMetadata answered
// in memory (the real one calls an external metadata API).
type pluginTestMetadataProvider struct {
	metadata_provider.Provider
}

func (p *pluginTestMetadataProvider) GetAnimeMetadata(_ metadata.Platform, mediaID int) (*metadata.AnimeMetadata, error) {
	media, ok := pluginTestMedia[mediaID]
	if !ok {
		return nil, fmt.Errorf("plugin test: no metadata for %d", mediaID)
	}
	return &metadata.AnimeMetadata{
		Titles:       map[string]string{"en": *media.Title.English},
		Episodes:     map[string]*metadata.EpisodeMetadata{},
		EpisodeCount: *media.Episodes,
	}, nil
}
