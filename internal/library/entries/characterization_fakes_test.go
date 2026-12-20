package anime_test

// Characterization tests for internal/library/anime (step S-17a of the refactor, #51).
// Since S-17b P4 the part that needs LocalFile lives here (internal/library/entries); the schedule
// and NormalizedMedia tests are in internal/catalog/anime.
//
// They lock what the package does today, right or wrong, so that splitting it (the anime and
// episode model to catalog, LocalFile to releases) can't change it unnoticed. They build their
// data in memory: the committed AniList fixtures aren't in git, and nothing here calls the network.
// When a test locks something that looks wrong, a comment says so.

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/catalog/metadata_provider"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	extbank "seanime/internal/modules/extensions/application/bank"
	"seanime/internal/releases/localfile"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"strconv"
	"sync"
	"testing"
)

// charMetadataProvider is the real metadata provider (its episode metadata wrapper works
// offline) with GetAnimeMetadata answered from a map. A media without an entry gets an error,
// never a network call.
type charMetadataProvider struct {
	metadata_provider.Provider
	mu       sync.Mutex
	metadata map[int]*metadata.AnimeMetadata
	calls    map[int]int
}

var errCharNoMetadata = errors.New("char test: no metadata")

func newCharMetadataProvider(t *testing.T) *charMetadataProvider {
	t.Helper()
	env := testutil.NewTestEnv(t)
	return &charMetadataProvider{
		Provider: metadata_provider.NewTestProviderWithEnv(env, env.MustNewDatabase(env.Logger()), extbank.NewStandalone()),
		metadata: map[int]*metadata.AnimeMetadata{},
		calls:    map[int]int{},
	}
}

func (p *charMetadataProvider) GetAnimeMetadata(_ metadata.Platform, mediaID int) (*metadata.AnimeMetadata, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls[mediaID]++
	if m, ok := p.metadata[mediaID]; ok {
		return m, nil
	}
	return nil, errCharNoMetadata
}

func (p *charMetadataProvider) set(mediaID int, m *metadata.AnimeMetadata) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.metadata[mediaID] = m
}

func (p *charMetadataProvider) ref() *util.Ref[metadata_provider.Provider] {
	return util.NewRef[metadata_provider.Provider](p)
}

// charPlatform answers GetAnime from a map. Any other platform call panics (nil embedded
// interface), which would show that the package started using it.
type charPlatform struct {
	platform.Platform
	mu    sync.Mutex
	media map[int]*anilist.BaseAnime
	calls []int
}

func newCharPlatform(media ...*anilist.BaseAnime) *charPlatform {
	p := &charPlatform{media: map[int]*anilist.BaseAnime{}}
	for _, m := range media {
		p.media[m.ID] = m
	}
	return p
}

func (p *charPlatform) GetAnime(_ context.Context, mediaID int) (*anilist.BaseAnime, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, mediaID)
	if m, ok := p.media[mediaID]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("char test: no media %d", mediaID)
}

func (p *charPlatform) ref() *util.Ref[platform.Platform] {
	return util.NewRef[platform.Platform](p)
}

// charMedia builds a BaseAnime. Each option changes one field.
type charMediaOpt func(*anilist.BaseAnime)

func charMedia(id int, title string, opts ...charMediaOpt) *anilist.BaseAnime {
	status := anilist.MediaStatusFinished
	format := anilist.MediaFormatTv
	episodes := 12
	romaji := title + " (romaji)"
	banner := fmt.Sprintf("https://img.invalid/banner/%d.jpg", id)
	cover := fmt.Sprintf("https://img.invalid/cover/%d.jpg", id)
	m := &anilist.BaseAnime{
		ID:          id,
		Status:      &status,
		Format:      &format,
		Episodes:    &episodes,
		BannerImage: &banner,
		CoverImage:  &anilist.BaseAnime_CoverImage{Large: &cover},
		Title: &anilist.BaseAnime_Title{
			English: &title,
			Romaji:  &romaji,
		},
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func withEpisodes(n int) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Episodes = &n }
}

func withNoEpisodeCount() charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Episodes = nil }
}

func withStatus(s anilist.MediaStatus) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Status = &s }
}

func withFormat(f anilist.MediaFormat) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Format = &f }
}

func withNextAiring(episode, airingAt, timeUntilAiring int) charMediaOpt {
	return func(m *anilist.BaseAnime) {
		m.NextAiringEpisode = &anilist.BaseAnime_NextAiringEpisode{Episode: episode, AiringAt: airingAt, TimeUntilAiring: timeUntilAiring}
	}
}

func withUserPreferred(title string) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Title.UserPreferred = &title }
}

// charEntry is one list entry of the AniList collection.
type charEntry struct {
	media    *anilist.BaseAnime
	status   anilist.MediaListStatus
	progress int
	score    float64
	repeat   int
}

// charCollection builds an AniList collection with one list per status, in the order the
// statuses first appear.
func charCollection(entries ...charEntry) *anilist.AnimeCollection {
	lists := make([]*anilist.AnimeCollection_MediaListCollection_Lists, 0)
	byStatus := map[anilist.MediaListStatus]*anilist.AnimeCollection_MediaListCollection_Lists{}
	for i, e := range entries {
		list, ok := byStatus[e.status]
		if !ok {
			status := e.status
			name := string(status)
			list = &anilist.AnimeCollection_MediaListCollection_Lists{Status: &status, Name: &name}
			byStatus[e.status] = list
			lists = append(lists, list)
		}
		status := e.status
		progress := e.progress
		score := e.score
		repeat := e.repeat
		list.Entries = append(list.Entries, &anilist.AnimeListEntry{
			ID:       1000 + i,
			Media:    e.media,
			Status:   &status,
			Progress: &progress,
			Score:    &score,
			Repeat:   &repeat,
		})
	}
	return &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{Lists: lists}}
}

// charMetadata builds AniDB-style metadata with the given main episodes and specials ("S1"...).
func charMetadata(media *anilist.BaseAnime, mainEpisodes int, specials ...string) *metadata.AnimeMetadata {
	episodes := make([]int, mainEpisodes)
	for i := range episodes {
		episodes[i] = i + 1
	}
	m := anime.NewAnimeMetadataFromEpisodeCount(media, episodes)
	for i, aniDBEpisode := range specials {
		m.Episodes[aniDBEpisode] = &metadata.EpisodeMetadata{
			Title:         "Special title " + aniDBEpisode,
			Episode:       aniDBEpisode,
			EpisodeNumber: i + 1,
			HasImage:      true,
		}
		m.SpecialCount++
	}
	for key, ep := range m.Episodes {
		if _, err := strconv.Atoi(key); err == nil {
			ep.Title = "Episode title " + key
		}
	}
	return m
}

// charFile builds a hydrated local file the way the scanner leaves it.
func charFile(mediaID int, path string, episode int, aniDBEpisode string, fileType localfile.LocalFileType) *localfile.LocalFile {
	lf := localfile.NewLocalFile(path, "/library")
	lf.MediaId = mediaID
	lf.Metadata = &localfile.LocalFileMetadata{Episode: episode, AniDBEpisode: aniDBEpisode, Type: fileType}
	return lf
}

func charMainFiles(mediaID int, title string, episodes ...int) []*localfile.LocalFile {
	ret := make([]*localfile.LocalFile, 0, len(episodes))
	for _, ep := range episodes {
		path := fmt.Sprintf("/library/%s/[Group] %s - %02d [1080p].mkv", title, title, ep)
		ret = append(ret, charFile(mediaID, path, ep, strconv.Itoa(ep), localfile.LocalFileTypeMain))
	}
	return ret
}

func episodeNumbers(eps []*anime.Episode) []int {
	ret := make([]int, 0, len(eps))
	for _, ep := range eps {
		ret = append(ret, ep.EpisodeNumber)
	}
	return ret
}
