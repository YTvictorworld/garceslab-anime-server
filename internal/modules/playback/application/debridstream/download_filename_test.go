package debridstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"seanime/internal/events"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/util"
	"seanime/internal/util/result"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// #278: the local download names its file after the Content-Disposition header or the link's
// path. A name holding "../" (also as "%2F") must not write outside the download folder: only
// its last part is used, and a name with nothing left keeps the default name.
func TestLocalDownloadFileNameCannotLeaveTheFolder(t *testing.T) {
	cases := []struct {
		name, path, disposition string
		want                    string // the file the download leaves in the destination
	}{
		{"an encoded slash in the link", "/dl/..%2F..%2Fescaped.mkv", "", "escaped.mkv"},
		{"an encoded backslash in the link", "/dl/..%5C..%5Cescaped.mkv", "", "escaped.mkv"},
		{"a header name with ../", "/dl/file", `attachment; filename="../../escaped.mkv"`, "escaped.mkv"},
		{"a header name with an encoded slash", "/dl/file", `attachment; filename="..%2F..%2Fescaped.mkv"`, "escaped.mkv"},
		{"a header name that is only dots", "/dl/file", `attachment; filename=".."`, "downloaded_torrent"},
		{"a header name that is only a slash", "/dl/file", `attachment; filename="/"`, "downloaded_torrent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initTestDownload(t, 1, func(int) time.Duration { return 0 })
			hm := initTestDownloadManager(t)

			logger := util.NewLogger()
			ws := events.NewMockWSEventManager(logger)
			parent := t.TempDir()
			destination := filepath.Join(parent, "library", "show")
			require.NoError(t, os.MkdirAll(destination, 0o755))
			// Files next to the download folder that the download must leave alone.
			require.NoError(t, os.WriteFile(filepath.Join(parent, "keep.txt"), []byte("keep"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(parent, "library", "keep.txt"), []byte("keep"), 0o644))
			body := []byte("episode data")

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.disposition != "" {
					w.Header().Set("Content-Disposition", tc.disposition)
				}
				w.Header().Set("Content-Type", "application/force-download")
				if r.Method == http.MethodHead {
					return
				}
				_, _ = w.Write(body)
			}))
			t.Cleanup(server.Close)

			repo := &Repository{
				hooks: hm,
				tune:  testTune,
				provider: mo.Some[debrid.Provider](&fakeDebridProvider{getTorrentDownloadUrl: func(debrid.DownloadTorrentOptions) (string, error) {
					return server.URL + tc.path, nil
				}}),
				logger:         logger,
				wsEventManager: ws,
				ctxMap:         result.NewMap[string, context.CancelFunc](),
			}

			waitForDownloadsBeforeCleanup(t, repo)
			require.NoError(t, repo.downloadTorrentItem("torrent-1", "show", destination))
			require.Eventually(t, func() bool {
				return hasDebridDownloadStatus(ws, "completed")
			}, 2*time.Second, 10*time.Millisecond)

			var files []string
			_ = filepath.Walk(parent, func(p string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					rel, _ := filepath.Rel(parent, p)
					files = append(files, filepath.ToSlash(rel))
				}
				return nil
			})
			require.ElementsMatch(t, []string{"keep.txt", "library/keep.txt", "library/show/" + tc.want}, files,
				"the download must write only its own file, inside its folder")

			data, err := os.ReadFile(filepath.Join(destination, tc.want))
			require.NoError(t, err, "the file should be in the download folder as %q", tc.want)
			require.Equal(t, string(body), string(data))
		})
	}
}

// #278: names Windows can't create, or that mean a device there, keep the default name, and a
// very long name is cut to 200 bytes with its extension kept.
func TestSafeDownloadFilenameRejectsNamesWindowsCannotUse(t *testing.T) {
	for _, name := range []string{
		"CON", "con.mkv", "PRN", "AUX.txt", "NUL", "nul.tar.gz", "COM1", "com9.mkv", "LPT1", "LPT9.mkv", "CON .mkv",
		"a:b.mkv", "stream.mkv:hidden", "bad\x01name.mkv", "tab\tname.mkv", "del\x7fname.mkv",
		"...", "....", ". .",
	} {
		if got, ok := safeDownloadFilename(name); ok {
			t.Errorf("safeDownloadFilename(%q) = %q, want it refused", name, got)
		}
	}
	for _, name := range []string{"Episode 01.mkv", "CONsole.mkv", "COM10.mkv", "LPT.mkv", "auxiliary.mkv", ".hidden.mkv"} {
		if got, ok := safeDownloadFilename(name); !ok || got != name {
			t.Errorf("safeDownloadFilename(%q) = %q, %v; want it kept", name, got, ok)
		}
	}

	long := strings.Repeat("é", 150) + ".mkv" // 304 bytes
	got, ok := safeDownloadFilename(long)
	if !ok || len(got) > 200 || !strings.HasSuffix(got, ".mkv") || !utf8.ValidString(got) {
		t.Errorf("safeDownloadFilename(long) = %q (%d bytes), %v; want at most 200 valid bytes ending in .mkv", got, len(got), ok)
	}
}
