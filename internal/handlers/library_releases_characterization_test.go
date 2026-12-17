package handlers

// Characterization tests of the routes that stay when the auto-select moves into the releases
// module and the local library scanner is parked (refactor steps S-14 and S-16b, PR 2 of the
// grouped refactor). They lock the exact JSON of the auto-select profile routes and of the
// library routes the web and the TV read (the library collection, an anime entry, the local
// files list), with files already in the database, recorded before any move. Parking the
// scanner must not change them. Regenerate only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"testing"

	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db_bridge"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/nakama"
	"seanime/internal/profiles/profilestest"
	"seanime/internal/releases/localfile"
	"seanime/internal/testmocks"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestCharacterizationLibraryAndAutoSelectRoutes(t *testing.T) {
	env, _ := newM2EnvWithClock(t, steppingClock())
	logger := zerolog.Nop()
	env.app.NakamaManager = nakama.NewManager(&nakama.NewManagerOptions{Logger: &logger, WSEventManager: env.app.WSEventManager,
		PlatformRef: env.app.AnilistPlatformRef, IsOfflineRef: util.NewRef(false)})
	meta := testmocks.NewFakeMetadataProviderBuilder()
	for _, id := range []int{profilestest.MediaAlpha, profilestest.MediaDelta} {
		meta = meta.WithAnimeMetadata(id, &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{
			"1": {Title: "First", Episode: "1", EpisodeNumber: 1, AbsoluteEpisodeNumber: 1, AirDate: "2020-01-01"},
			"2": {Title: "Second", Episode: "2", EpisodeNumber: 2, AbsoluteEpisodeNumber: 2, AirDate: "2020-01-08"},
		}})
	}
	env.app.MetadataProviderRef = util.NewRef[metadata_provider.Provider](meta.Build())
	env.app.FillerManager = fillermanager.New(&fillermanager.NewFillerManagerOptions{DB: env.app.Database, Logger: &logger})
	_, tokA := env.session("Ana", "tv")
	r := &charRecorder{env: env}

	// The auto-select profile: none, saved, read back, deleted.
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("POST", "/api/v1/auto-select/profile", "tv", tokA, map[string]any{"profile": map[string]any{
		"providers": []string{"animetosho"}, "releaseGroups": []string{"SubsPlease"}, "resolutions": []string{"1080p", "720p"},
		"excludeTerms": []string{"CamRip"}, "preferredLanguages": []string{"Spanish"}, "multipleAudioPreference": "prefer",
		"minSeeders": 3, "uncachedLanguage": "wait"}})
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("DELETE", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)

	// The library with files already in the database (a scan from before the scanner was
	// parked): matched, unmatched and ignored.
	r.do("POST", "/api/v1/anilist/list-entry", "tv", tokA, map[string]any{"mediaId": profilestest.MediaAlpha, "status": "CURRENT", "progress": 1, "type": "anime"})
	lfs := []*localfile.LocalFile{
		localfile.NewLocalFile("/anime/Alpha/Alpha - 01.mkv", "/anime"),
		localfile.NewLocalFile("/anime/Alpha/Alpha - 02.mkv", "/anime"),
		localfile.NewLocalFile("/anime/Unknown/Unknown - 01.mkv", "/anime"),
		localfile.NewLocalFile("/anime/Ignored/Ignored - 01.mkv", "/anime"),
	}
	for i, lf := range lfs[:2] {
		lf.MediaId = profilestest.MediaAlpha
		lf.Metadata = &localfile.LocalFileMetadata{Episode: i + 1, AniDBEpisode: []string{"1", "2"}[i], Type: localfile.LocalFileTypeMain}
		lf.Locked = true
	}
	lfs[3].Ignored = true
	_, err := db_bridge.InsertLocalFiles(env.app.Database, lfs)
	require.NoError(t, err)
	r.do("GET", "/api/v1/library/local-files", "tv", tokA, nil)
	r.do("GET", "/api/v1/library/collection", "tv", tokA, nil)
	r.do("GET", "/api/v1/library/anime-entry/1001", "tv", tokA, nil)
	r.do("GET", "/api/v1/library/anime-entry/1004", "tv", tokA, nil)

	r.check(t, "library_releases_characterization.golden")
}
