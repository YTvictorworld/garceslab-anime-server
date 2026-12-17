package scanner

// TestMatcherWithOfflineDB was in matcher_test.go: it builds the matcher's media with the
// scanner's media fetcher, so it stayed with the scanner when the matcher moved to the releases
// module (refactor step S-14).

import (
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/releases/application/matching"
	"seanime/internal/releases/localfile"
	"seanime/internal/util"
	"testing"
)

// TestMatcherWithOfflineDB tests matching using the anime-offline-database.
// MediaFetcher is initialized with DisableAnimeCollection=true and Enhanced=true.
func TestMatcherWithOfflineDB(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}

	wrapper := newScannerFixtureWrapper(t)
	logger := wrapper.Logger

	scanLogger, err := matching.NewConsoleScanLogger()
	if err != nil {
		t.Fatal("expected result, got error:", err.Error())
	}

	dir := wrapper.LibraryDir

	t.Log("Initializing MediaFetcher with anime-offline-database...")

	mf, err := NewMediaFetcher(t.Context(), &MediaFetcherOptions{
		Enhanced:                   true,
		EnhanceWithOfflineDatabase: true, // Use offline database
		PlatformRef:                util.NewRef[platform.Platform](wrapper.Platform),
		LocalFiles:                 []*localfile.LocalFile{}, // Empty, we don't need local files for fetching
		CompleteAnimeCache:         wrapper.CompleteAnimeCache,
		MetadataProviderRef:        util.NewRef(wrapper.MetadataProvider),
		Logger:                     logger,
		AnilistRateLimiter:         wrapper.AnilistRateLimiter,
		ScanLogger:                 scanLogger,
		DisableAnimeCollection:     true, // Only use offline database
	})
	if err != nil {
		t.Fatal("Failed to create MediaFetcher:", err.Error())
	}

	t.Logf("MediaFetcher initialized with %d media entries", len(mf.AllMedia))

	mc := matching.NewMediaContainer(&matching.MediaContainerOptions{
		AllMedia:   mf.AllMedia,
		ScanLogger: scanLogger,
	})

	tests := []struct {
		name            string
		paths           []string
		expectedMediaId int
	}{
		{
			name: "Death Note - 1535",
			paths: []string{
				"E:/Anime/Death Note/[SubsPlease] Death Note - 01 (1080p).mkv",
				"E:/Anime/Death Note/[SubsPlease] Death Note - 02 (1080p).mkv",
			},
			expectedMediaId: 1535,
		},
		{
			name: "Fullmetal Alchemist Brotherhood - 5114",
			paths: []string{
				"E:/Anime/Fullmetal Alchemist Brotherhood/[HorribleSubs] Fullmetal Alchemist Brotherhood - 01 [1080p].mkv",
			},
			expectedMediaId: 5114,
		},
		{
			name: "Attack on Titan S1 - 16498",
			paths: []string{
				"E:/Anime/Attack on Titan/Shingeki.no.Kyojin.S01E01.1080p.BluRay.x264.mkv",
			},
			expectedMediaId: 16498,
		},
		{
			name: "Demon Slayer S1 - 101922",
			paths: []string{
				"E:/Anime/Kimetsu no Yaiba/[SubsPlease] Kimetsu no Yaiba - 01 (1080p).mkv",
			},
			expectedMediaId: 101922,
		},
		{
			name: "Jujutsu Kaisen S1 - 113415",
			paths: []string{
				"E:/Anime/Jujutsu Kaisen/[SubsPlease] Jujutsu Kaisen - 01 (1080p).mkv",
			},
			expectedMediaId: 113415,
		},
		{
			name: "Spy x Family S1 - 140960",
			paths: []string{
				"E:/Anime/Spy x Family/[SubsPlease] Spy x Family - 01 (1080p).mkv",
			},
			expectedMediaId: 140960,
		},
		{
			name: "One Punch Man S1 - 21087",
			paths: []string{
				"E:/Anime/One Punch Man/[HorribleSubs] One Punch Man - 01 [1080p].mkv",
			},
			expectedMediaId: 21087,
		},
		{
			name: "My Hero Academia S1 - 21459",
			paths: []string{
				"E:/Anime/Boku no Hero Academia/[SubsPlease] Boku no Hero Academia - 01 (1080p).mkv",
			},
			expectedMediaId: 21459,
		},
		{
			name: "Spirited Away - 199",
			paths: []string{
				"E:/Anime/Spirited Away/Spirited.Away.2001.1080p.BluRay.x264.mkv",
			},
			expectedMediaId: 199,
		},
		{
			name: "Your Name - 21519",
			paths: []string{
				"E:/Anime/Your Name/Kimi.no.Na.wa.2016.1080p.BluRay.x264.mkv",
			},
			expectedMediaId: 21519,
		},
		{
			name: "Steins Gate - 9253",
			paths: []string{
				"E:/Anime/Steins Gate/Steins.Gate.S01E01.1080p.BluRay.x264.mkv",
			},
			expectedMediaId: 9253,
		},
		{
			name: "Re Zero S1 - 21355",
			paths: []string{
				"E:/Anime/Re Zero/[SubsPlease] Re Zero kara Hajimeru Isekai Seikatsu - 01 (1080p).mkv",
			},
			expectedMediaId: 21355,
		},
		{
			name: "Mob Psycho 100 S1 - 21507",
			paths: []string{
				"E:/Anime/Mob Psycho 100/[HorribleSubs] Mob Psycho 100 - 01 [1080p].mkv",
			},
			expectedMediaId: 21507,
		},
		{
			name: "Mob Psycho 100 S3 - 140439",
			paths: []string{
				"E:/Anime/Mob Psycho 100/[HorribleSubs] Mob Psycho 100 III - 01 [1080p].mkv",
			},
			expectedMediaId: 140439,
		},
		{
			name: "Chainsaw Man - 127230",
			paths: []string{
				"E:/Anime/Chainsaw Man/[SubsPlease] Chainsaw Man - 01 (1080p).mkv",
			},
			expectedMediaId: 127230,
		},
		{
			name: "KonoSuba S1 - 21202",
			paths: []string{
				"E:/Anime/KonoSuba/[HorribleSubs] Kono Subarashii Sekai ni Shukufuku wo! - 01 [1080p].mkv",
			},
			expectedMediaId: 21202,
		},
		{
			name: "FMAB alternate name - 5114",
			paths: []string{
				"E:/Anime/FMAB/FMAB.S01E01.1080p.BluRay.x264.mkv",
			},
			expectedMediaId: 5114,
		},
		{
			name: "Kekkai Sensen - 20727",
			paths: []string{
				"E:/Anime/[Anime Time] Kekkai Sensen (Blood Blockade Battlefront) S01+02+OVA+Extra [Dual Audio][BD][1080p][HEVC 10bit x265][AAC][Eng Sub]/Blood Blockade Battlefront/NC/Blood Blockade Battlefront - NCED.mkv",
			},
			expectedMediaId: 20727,
		},
		{
			name: "ACCA 13-ku Kansatsu-ka - 21823",
			paths: []string{
				"E:/Anime/ACCA 13-ku Kansatsu-ka/[Judas] ACCA 13-ku Kansatsu-ka (Season 1) [BD 1080p][HEVC x265 10bit][Dual-Audio][Eng-Subs]/Extras/[Judas] ACCA 13-ku Kansatsu-ka - Ending.mkv",
			},
			expectedMediaId: 21823,
		},
		{
			name: "Akebi-chan no Sailor Fuku - 131548",
			paths: []string{
				"E:/Anime/Akebi-chan no Sailor Fuku/[Anime Time] Akebi-chan no Sailor Fuku - 01 [1080p][HEVC 10bit x265][AAC][Multi Sub].mkv",
			},
			expectedMediaId: 131548,
		},
		{
			name: "Pluto - 99088",
			paths: []string{
				"E:/Anime/PLUTO/Pluto S01 1080p Dual Audio WEBRip DD+ x265-EMBER/S01E01-Episode 1 [59596368].mkv",
			},
			expectedMediaId: 99088,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create local files for this test case
			var lfs []*localfile.LocalFile
			for _, path := range tt.paths {
				lf := localfile.NewLocalFile(path, dir)
				lfs = append(lfs, lf)
			}

			matcher := &matching.Matcher{
				LocalFiles:        lfs,
				MediaContainer:    mc,
				Logger:            logger,
				ScanLogger:        scanLogger,
				ScanSummaryLogger: nil,
				Debug:             true,
			}

			err := matcher.MatchLocalFilesWithMedia()
			if err != nil {
				t.Fatal("Error while matching:", err.Error())
			}

			for _, lf := range lfs {
				if lf.MediaId == tt.expectedMediaId {
					t.Logf("SUCCESS: %s -> media id: %d", lf.Name, lf.MediaId)
				} else if lf.MediaId == 0 {
					t.Errorf("UNMATCHED: %s (expected %d)", lf.Name, tt.expectedMediaId)
				} else {
					t.Errorf("WRONG MATCH: %s -> got %d, expected %d", lf.Name, lf.MediaId, tt.expectedMediaId)
				}
			}
		})
	}
}
