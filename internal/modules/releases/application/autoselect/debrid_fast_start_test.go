package autoselect

// Issue #43: debrid file selection on the file lists TorBox's cache check returns (file IDs are
// the files' paths), run through the real torrent analyzer, which no longer fetches the AniList
// relation tree.

import (
	"context"
	"path"
	"sync"
	"testing"
	"time"

	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/util"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/require"
)

// fastStartDebrid is a debrid provider that only answers GetTorrentInfo, from fixed file lists.
type fastStartDebrid struct {
	debrid.Provider
	mu    sync.Mutex
	files map[string][]string // info hash -> paths, in TorBox's order
	delay time.Duration
	calls int
}

// torboxLikeInfo builds the TorrentInfo the TorBox provider returns for a cached torrent: ID is
// the path in the torrent, Path the same with a leading slash, Name the base name.
func torboxLikeInfo(hash string, paths []string) *debrid.TorrentInfo {
	info := &debrid.TorrentInfo{Hash: hash}
	for i, p := range paths {
		info.Files = append(info.Files, &debrid.TorrentItemFile{
			ID: p, Index: i, Name: path.Base(p), Path: "/" + p, Size: int64(1000 + i),
		})
	}
	return info
}

func (d *fastStartDebrid) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	d.mu.Lock()
	d.calls++
	d.mu.Unlock()
	time.Sleep(d.delay)
	return torboxLikeInfo(opts.InfoHash, d.files[opts.InfoHash]), nil
}

// singleMediaAnilist answers the hydrator's one request for the media itself and counts calls.
type singleMediaAnilist struct {
	anilist.AnilistClient
	media *anilist.CompleteAnime
	mu    sync.Mutex
	calls int
}

func (c *singleMediaAnilist) CompleteAnimeByID(context.Context, *int, ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return &anilist.CompleteAnimeByID{Media: c.media}, nil
}

type singleMediaPlatform struct {
	platform.Platform
	client *singleMediaAnilist
}

func (p *singleMediaPlatform) GetAnilistClient() anilist.AnilistClient { return p.client }

func bleachMedia() *anilist.CompleteAnime {
	tv := anilist.MediaFormatTv
	finished := anilist.MediaStatusFinished
	eps := 366
	return &anilist.CompleteAnime{
		ID: 269, Format: &tv, Status: &finished, Episodes: &eps,
		Title: &anilist.CompleteAnime_Title{Romaji: new("Bleach"), English: new("Bleach")},
	}
}

func newFastStartAutoSelect(meta *metadata.AnimeMetadata, media *anilist.CompleteAnime) (*AutoSelect, *singleMediaAnilist) {
	s := newTestAutoSelect()
	var p metadata_provider.Provider = &fakeMetadataProvider{meta: meta}
	s.metadataProvider = util.NewRef(p)
	client := &singleMediaAnilist{media: media}
	s.platform = util.NewRef[platform.Platform](&singleMediaPlatform{client: client})
	return s, client
}

func fakeProviderExt() extension.AnimeTorrentProviderExtension {
	return extension.NewAnimeTorrentProviderExtension(&extension.Extension{
		ID: "fake-provider", Type: extension.TypeAnimeTorrentProvider, Name: "Test Provider",
	}, &TestSearchProvider{})
}

// The #37 fallback rules and the #39 season guard give the same file on TorBox's cached file
// lists as before, and the file ID they return is that file's path.
func TestSelectFileFromDebrid_CachedFileListKeepsSelectionRules(t *testing.T) {
	tests := []struct {
		name    string
		paths   []string
		episode int
		want    int // index in paths; -1: no file
	}{
		{
			name:    "#37 absolute 98 in a season 5 pack: S05E07 by season/episode metadata",
			paths:   seasonPack(5, 1, 20, sxxexxName),
			episode: 98,
			want:    6,
		},
		{
			name:    "#39 absolute 7, S05E07 listed before S01E07: S01E07",
			paths:   []string{sxxexxName(5, 7), sxxexxName(1, 7)},
			episode: 7,
			want:    1,
		},
		{
			name:    "#39 absolute 7, only a season 5 pack: no file",
			paths:   seasonPack(5, 1, 20, sxxexxName),
			episode: 7,
			want:    -1,
		},
		{
			name:    "#39 absolute 7, complete series listing season 5 first: S01E07",
			paths:   append(seasonPack(5, 1, 20, sxxexxName), seasonPack(1, 1, 20, sxxexxName)...),
			episode: 7,
			want:    26,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			media := bleachMedia()
			s, client := newFastStartAutoSelect(bleachLikeMetadata(), media)
			d := &fastStartDebrid{files: map[string][]string{"h1": tt.paths}}
			tor := &hibiketorrent.AnimeTorrent{Name: "Bleach pack", InfoHash: "h1", MagnetLink: "magnet:?xt=urn:btih:h1", IsBatch: true}

			res, err := s.selectFileFromDebrid(context.Background(), media, tt.episode, tor, fakeProviderExt(), d)
			require.Equal(t, 1, d.calls, "one file list lookup")
			require.LessOrEqual(t, client.calls, 1, "no AniList relation tree")
			if tt.want < 0 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.paths[tt.want], res.DebridFileID)
			require.Equal(t, "/"+tt.paths[tt.want], debridFilePath(res))
		})
	}
}

// Files with the same name in different folders get distinct IDs (their paths), so the season
// guard's choice is the file that is added and linked, not its namesake.
func TestSelectFileFromDebrid_SameNameInSeasonFolders(t *testing.T) {
	media := bleachMedia()
	s, _ := newFastStartAutoSelect(bleachLikeMetadata(), media)
	paths := []string{
		"Bleach/Season 05/Bleach - S05E07.mkv",
		"Bleach/Season 01/Bleach - S01E07.mkv",
	}
	d := &fastStartDebrid{files: map[string][]string{"h2": paths}}
	tor := &hibiketorrent.AnimeTorrent{Name: "Bleach", InfoHash: "h2", MagnetLink: "magnet:?xt=urn:btih:h2"}

	res, err := s.selectFileFromDebrid(context.Background(), media, 7, tor, fakeProviderExt(), d)
	require.NoError(t, err)
	require.Equal(t, paths[1], res.DebridFileID)
}

// The time spent in the file list lookup and in the analysis is recorded for the timing log.
func TestSelectFileFromDebrid_RecordsStepTimings(t *testing.T) {
	media := bleachMedia()
	s, _ := newFastStartAutoSelect(bleachLikeMetadata(), media)
	d := &fastStartDebrid{files: map[string][]string{"h3": {sxxexxName(1, 7)}}, delay: 30 * time.Millisecond}
	tor := &hibiketorrent.AnimeTorrent{Name: "Bleach 07", InfoHash: "h3", MagnetLink: "magnet:?xt=urn:btih:h3"}

	ctx, timer := withStepTimer(context.Background())
	_, err := s.selectFileFromDebrid(ctx, media, 7, tor, fakeProviderExt(), d)
	require.NoError(t, err)
	require.GreaterOrEqual(t, time.Duration(timer.fileList.Load()), 30*time.Millisecond)
	require.Greater(t, timer.analyze.Load(), int64(0))
}
