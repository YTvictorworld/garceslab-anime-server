package summary

import (
	"fmt"
	"sync"
	"testing"

	"seanime/internal/releases/localfile"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime: the matcher and the hydrator log from many goroutines during a scan.
// Every log must be kept, and `go test -race` must not report a data race.
func TestScanSummaryLogger_ConcurrentLogsAreAllKept(t *testing.T) {
	l := NewScanSummaryLogger()

	const files = 50
	const logsPerFile = 20
	lfs := make([]*localfile.LocalFile, 0, files)
	for i := 0; i < files; i++ {
		lfs = append(lfs, localfile.NewLocalFile(fmt.Sprintf("/anime/Show/Show - %02d.mkv", i+1), "/anime"))
	}

	var wg sync.WaitGroup
	for _, lf := range lfs {
		for j := 0; j < logsPerFile; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				l.LogMetadataMain(lf, j, fmt.Sprint(j))
			}()
		}
	}
	wg.Wait()

	require.Equal(t, files*logsPerFile, len(l.Logs), "logs were lost")
	for _, lf := range lfs {
		require.Equal(t, logsPerFile, len(l.getFileLogs(lf)), lf.Name)
	}
}
