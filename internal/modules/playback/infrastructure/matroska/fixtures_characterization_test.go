package mkvparser

// Characterization test of the Matroska parser on the repository's small fixture files (refactor
// step S-15, PR 3 of the grouped refactor). The TV's audio and subtitle menus, the subtitle
// stream of direct play and the subtitle-aware auto-select read what this parser returns; this
// test locks the tracks, attachments, chapters, codec string and every subtitle event of each
// fixture before playback moves into its own module. The expected output is a golden file in
// testdata/; regenerate it only on purpose:
//
//	go test ./internal/mkvparser -run Characterization -update-golden

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/util"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// characterizationFixtures are the Matroska files already in the repository, relative to the
// module root (the fixtures stay where their owners keep them).
var characterizationFixtures = []string{
	"internal/e2e/phase2/fixture/sample.mkv",
	"internal/modules/releases/application/trackprobe/testdata/multisub.mkv",
	"internal/modules/releases/application/trackprobe/testdata/spa-dub.mkv",
	"internal/modules/releases/application/trackprobe/testdata/spa-signs.mkv",
	"internal/modules/releases/application/trackprobe/testdata/eng-fre.mkv",
}

func moduleRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found")
		dir = parent
	}
}

func TestCharacterizationMkvParserFixtures(t *testing.T) {
	root := moduleRoot(t)
	var out bytes.Buffer
	for _, rel := range characterizationFixtures {
		path := filepath.Join(root, rel)
		fmt.Fprintf(&out, "## %s\n", rel)

		f, err := os.Open(path)
		require.NoError(t, err)
		_, isMkv := ReadIsMkvOrWebm(f)
		fmt.Fprintf(&out, "isMkvOrWebm=%v\n", isMkv)
		_, err = f.Seek(0, 0)
		require.NoError(t, err)

		parser := NewMetadataParser(f, util.NewLogger())
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		md := parser.GetMetadata(ctx)
		require.NoError(t, md.Error)
		b, err := json.MarshalIndent(md, "", "  ")
		require.NoError(t, err)
		out.Write(b)
		out.WriteString("\n")
		fmt.Fprintf(&out, "cues=%d\n", len(md.Cues))

		// Every subtitle event, read from the start of the file as the direct-play subtitle
		// stream does for a playback that starts at 0.
		reader, err := os.Open(path)
		require.NoError(t, err)
		subs, errs, _ := parser.ExtractSubtitles(ctx, reader, 0, 0, 0)
		n := 0
		for ev := range subs {
			b, err := json.Marshal(ev)
			require.NoError(t, err)
			fmt.Fprintf(&out, "sub %s\n", b)
			n++
		}
		if err := <-errs; err != nil {
			fmt.Fprintf(&out, "subtitle error: %v\n", err)
		}
		fmt.Fprintf(&out, "subtitle events=%d\n", n)
		_ = reader.Close()

		// After a seek: the subtitle stream starts at the cluster after the byte offset (minus a
		// back-off) and skips events that end before the seek time.
		st, err := os.Stat(path)
		require.NoError(t, err)
		reader, err = os.Open(path)
		require.NoError(t, err)
		subs, errs, _ = parser.ExtractSubtitles(ctx, reader, st.Size()/2, 64*1024, md.Duration/2)
		n = 0
		for ev := range subs {
			b, err := json.Marshal(ev)
			require.NoError(t, err)
			fmt.Fprintf(&out, "seek sub %s\n", b)
			n++
		}
		if err := <-errs; err != nil {
			fmt.Fprintf(&out, "seek subtitle error: %v\n", err)
		}
		fmt.Fprintf(&out, "seek subtitle events=%d\n\n", n)
		_ = reader.Close()
		_ = f.Close()
		cancel()
	}

	path := filepath.Join("testdata", "fixtures_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, out.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), out.String(), "the parser's output changed (golden file %s)", path)
}

// BenchmarkMetadataParser measures reading the metadata of the largest fixture (the TV asks for
// it on every direct play), to compare a restructured parser with main.
func BenchmarkMetadataParser(b *testing.B) {
	path := filepath.Join(moduleRoot(b), characterizationFixtures[len(characterizationFixtures)-1])
	data, err := os.ReadFile(path)
	require.NoError(b, err)
	logger := util.NewLogger()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parser := NewMetadataParser(bytes.NewReader(data), logger)
		parser.SetLoggerEnabled(false)
		if md := parser.GetMetadata(context.Background()); md.Error != nil {
			b.Fatal(md.Error)
		}
	}
}
