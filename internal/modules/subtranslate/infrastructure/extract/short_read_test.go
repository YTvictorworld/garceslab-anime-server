package extract

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A CDN that answers at most 64 KiB per range request must not look like the end of the file
// (review round 1): every line still arrives, with the scan too.
func TestShortRangeAnswersAreReadToTheEnd(t *testing.T) {
	for _, scan := range []bool{false, true} {
		t.Run(fmt.Sprint("scan=", scan), func(t *testing.T) {
			o := mkvOpts{}
			if scan {
				o.noSubCues = true
			}
			e := newEnv(t, o, Options{AllowScan: true})
			data := e.file.data
			e.srv.hook = func(_ int, w http.ResponseWriter, r *http.Request) bool {
				spec, _ := strings.CutPrefix(r.Header.Get("Range"), "bytes=")
				a, b, _ := strings.Cut(spec, "-")
				start, _ := strconv.ParseInt(a, 10, 64)
				end, _ := strconv.ParseInt(b, 10, 64)
				size := int64(len(data))
				if end >= size {
					end = size - 1
				}
				if end-start+1 > 64<<10 {
					end = start + 64<<10 - 1
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
				w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[start : end+1])
				return true
			}
			h := e.header(t)
			batches, err := e.collect(t, h, tASS, -1)
			require.NoError(t, err)
			require.Equal(t, e.file.ass, flatten(batches))
		})
	}
}
