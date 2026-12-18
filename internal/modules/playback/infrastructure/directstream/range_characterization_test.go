package directstream

// Characterization test of the direct-stream byte serving (refactor step S-15, PR 3 of the
// grouped refactor). The TV's direct play reads /api/v1/directstream/stream with HEAD and Range
// requests (start, seek, thumbnails); this test locks the status codes, the headers and which
// bytes come back, for a debrid/URL stream (proxied from the service through the file cache) and
// for a local file, before playback moves into its own module. The expected answers are a golden
// file in testdata/; regenerate it only on purpose:
//
//	go test ./internal/directstream -run Characterization -update-golden

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/anilist"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/releases/localfile"
	"seanime/internal/util/result"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// rangeCases are the requests the TV and the web player make: the first play, seeks, the end of
// the file (the Matroska cues), suffix and bounded ranges, thumbnails and broken headers.
var rangeCases = []struct {
	name, method, rangeHeader, query string
}{
	{"HEAD", http.MethodHead, "", ""},
	{"GET without Range", http.MethodGet, "", ""},
	{"open-ended from start", http.MethodGet, "bytes=0-", ""},
	{"bounded first KB", http.MethodGet, "bytes=0-1023", ""},
	{"bounded middle", http.MethodGet, "bytes=5000-9999", ""},
	{"open-ended middle", http.MethodGet, "bytes=1000-", ""},
	{"open-ended near end", http.MethodGet, "bytes=200000-", ""},
	{"suffix", http.MethodGet, "bytes=-500", ""},
	{"last byte", http.MethodGet, "bytes=262143-", ""},
	{"past the end", http.MethodGet, "bytes=999999-", ""},
	{"malformed", http.MethodGet, "bytes=abc", ""},
	{"thumbnail range", http.MethodGet, "bytes=100-199", "thumbnail=true"},
}

// volatileHeaders change with the clock or the host.
var volatileHeaders = map[string]bool{"Date": true, "Last-Modified": true}

func characterizationPayload() []byte {
	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	return payload
}

// recordRangeResponses requests every case and writes the answers. systemTypes says to write the
// Content-Type that Go takes from the system's MIME table for .mkv (it differs between Linux
// distributions: video/matroska or video/x-matroska) as a marker, so the golden file doesn't
// depend on the machine.
func recordRangeResponses(t *testing.T, out *strings.Builder, serverURL string, systemTypes bool) {
	t.Helper()
	// Generous timeout: the answers are what is locked here, not the time (issue #199).
	client := &http.Client{Timeout: 30 * time.Second}
	for _, tc := range rangeCases {
		url := serverURL + "/api/v1/directstream/stream"
		if tc.query != "" {
			url += "?" + tc.query
		}
		req, err := http.NewRequest(tc.method, url, nil)
		require.NoError(t, err)
		if tc.rangeHeader != "" {
			req.Header.Set("Range", tc.rangeHeader)
		}
		resp, err := client.Do(req)
		require.NoError(t, err, tc.name)
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, err, tc.name)

		fmt.Fprintf(out, "%s %s Range=%q -> %d\n", tc.method, tc.name, tc.rangeHeader, resp.StatusCode)
		var names []string
		for k := range resp.Header {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			v := strings.Join(resp.Header.Values(k), ", ")
			if volatileHeaders[k] {
				v = "<volatile>"
			}
			if systemTypes && k == "Content-Type" && v == mime.TypeByExtension(".mkv") && v != "" {
				v = "<system MIME type of .mkv>"
			}
			fmt.Fprintf(out, "  %s: %s\n", k, v)
		}
		sum := sha256.Sum256(body)
		fmt.Fprintf(out, "  body: %d bytes sha256=%s\n", len(body), hex.EncodeToString(sum[:8]))
	}
}

func TestCharacterizationDirectStreamRanges(t *testing.T) {
	payload := characterizationPayload()
	var out strings.Builder

	// A debrid or URL stream: the server proxies the service's file and caches it on disk.
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("X-Cdn", "yes")
		http.ServeContent(w, r, "video.mkv", time.Time{}, bytes.NewReader(payload))
	}))
	defer cdn.Close()

	manager := newHTTPStreamTestManager()
	stream := &UrlStream{
		httpBaseStream: httpBaseStream{
			streamUrl: cdn.URL + "/video.mkv",
			BaseStream: BaseStream{
				manager:               manager,
				logger:                manager.Logger,
				subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
				activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
			},
		},
	}
	require.Equal(t, "video/x-matroska", stream.LoadContentType())
	server := httptest.NewServer(stream.GetStreamHandler())
	out.WriteString("## URL stream (debrid and URL streams)\n")
	recordRangeResponses(t, &out, server.URL, false)
	server.Close()
	require.NoError(t, stream.Close())

	// A local file.
	path := filepath.Join(t.TempDir(), "episode.mkv")
	require.NoError(t, os.WriteFile(path, payload, 0o644))
	lfManager := &Manager{
		Logger:          newHTTPStreamTestManager().Logger,
		playbackCtx:     context.Background(),
		animeCollection: mo.None[*anilist.AnimeCollection](),
		parserCache:     result.NewCache[string, *mkvparser.MetadataParser](),
	}
	lf := &LocalFileStream{
		localFile: &localfile.LocalFile{Path: path},
		BaseStream: BaseStream{
			manager:               lfManager,
			logger:                lfManager.Logger,
			media:                 &anilist.BaseAnime{ID: 1},
			subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		},
	}
	server = httptest.NewServer(lf.GetStreamHandler())
	out.WriteString("\n## local file\n")
	recordRangeResponses(t, &out, server.URL, true)
	server.Close()

	got := strings.ReplaceAll(out.String(), path, "<path>")
	golden := filepath.Join("testdata", "range_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(golden, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), got, "the direct-stream answers changed (golden file %s)", golden)
}
