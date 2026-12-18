package cassette

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test (#254): every segment request replaced the pipeline's kill channel without a
// lock while other requests of the same pipeline read it (a data race, reported by -race), and a
// request that replaced it left the requests already waiting with a channel no kill would close.
// Several players' requests for the same file and quality reach one pipeline at once.
func TestSegmentRequestsAtTheSameTimeDoNotRace(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	c := newTestCassette(t, segmentFfmpeg(t), ffprobe)
	info := charMediaInfos()[0].info
	_, err := c.GetMaster(context.Background(), testMediaPath, "episodehash", info, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")

	start := make(chan struct{})
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func(seg int32) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			<-start
			_, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", info, P480, seg, "client")
			errs <- err
		}(int32(i % 2))
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}
