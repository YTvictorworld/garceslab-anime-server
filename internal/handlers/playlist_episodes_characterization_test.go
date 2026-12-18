package handlers

// Characterization test of the playlist episodes route (refactor step S-15, PR 3 of the grouped
// refactor): the playlist editor lists the episodes of an anime from the local files (or, before
// Nakama was parked, from the Nakama host's library when connected to one). It locks the answers
// before Nakama is parked and the playlists move with playback. Regenerate the golden file only
// on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db_bridge"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/nakama"
	"seanime/internal/profiles/profilestest"
	"seanime/internal/releases/localfile"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"strconv"
	"testing"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

func TestCharacterizationPlaylistEpisodesEndpoint(t *testing.T) {
	// The local files are cached in a package-level variable of db_bridge: start and end empty,
	// so the answers don't depend on the tests that ran before in this process.
	db_bridge.SetLocalFilesCache(mo.None[[]*localfile.LocalFile](), 0)
	t.Cleanup(func() { db_bridge.SetLocalFilesCache(mo.None[[]*localfile.LocalFile](), 0) })
	env, _ := newM2EnvWithClock(t, steppingClock())
	logger := zerolog.Nop()
	env.app.NakamaManager = nakama.NewManager(&nakama.NewManagerOptions{Logger: &logger, WSEventManager: env.app.WSEventManager,
		PlatformRef: env.app.AnilistPlatformRef, IsOfflineRef: util.NewRef(false)})
	meta := testmocks.NewFakeMetadataProviderBuilder().WithAnimeMetadata(profilestest.MediaAlpha, &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{
		"1": {Title: "First", Episode: "1", EpisodeNumber: 1, AbsoluteEpisodeNumber: 1, AirDate: "2020-01-01"},
		"2": {Title: "Second", Episode: "2", EpisodeNumber: 2, AbsoluteEpisodeNumber: 2, AirDate: "2020-01-08"},
	}})
	env.app.MetadataProviderRef = util.NewRef[metadata_provider.Provider](meta.Build())
	_, tokA := env.session("Ana", "tv")
	r := &charRecorder{env: env}

	// Without local files in the database.
	r.do("GET", "/api/v1/playlist/episodes/"+strconv.Itoa(profilestest.MediaAlpha), "tv", tokA, nil)

	r.do("POST", "/api/v1/anilist/list-entry", "tv", tokA, map[string]any{"mediaId": profilestest.MediaAlpha, "status": "CURRENT", "progress": 1, "type": "anime"})
	lfs := []*localfile.LocalFile{
		localfile.NewLocalFile("/anime/Alpha/Alpha - 01.mkv", "/anime"),
		localfile.NewLocalFile("/anime/Alpha/Alpha - 02.mkv", "/anime"),
	}
	for i, lf := range lfs {
		lf.MediaId = profilestest.MediaAlpha
		lf.Metadata = &localfile.LocalFileMetadata{Episode: i + 1, AniDBEpisode: []string{"1", "2"}[i], Type: localfile.LocalFileTypeMain}
	}
	_, err := db_bridge.InsertLocalFiles(env.app.Database, lfs)
	require.NoError(t, err)

	r.do("GET", "/api/v1/playlist/episodes/"+strconv.Itoa(profilestest.MediaAlpha), "tv", tokA, nil)
	r.do("GET", "/api/v1/playlist/episodes/424242", "tv", tokA, nil) // not in the library
	r.do("GET", "/api/v1/playlist/episodes/abc", "tv", tokA, nil)    // bad id

	r.check(t, "playlist_episodes_characterization.golden")
}
