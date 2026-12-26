package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/domain"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

var (
	laptopFile = domain.OCRFile{Provider: "torbox", InfoHash: "aaa", FileID: "1"}
	tvFile     = domain.OCRFile{Provider: "torbox", InfoHash: "bbb", FileID: "2"}
)

// ocrHandler is a handler whose OCR knows laptop's session s1 (file aaa) and tv's direct play
// (file bbb); file aaa has track 3 recognised.
func ocrHandler(t *testing.T) (*Handler, *[]string) {
	t.Helper()
	var requested []string
	h := NewHandler(nil, nil, Ports{ClientID: func(c echo.Context) string { return c.Request().Header.Get("X-Seanime-Client-Id") }})
	allowed := map[string]int{}
	h.SetOCR(&OCRPort{
		Tracks: func(f domain.OCRFile) []ocrtracks.Record {
			if f == laptopFile {
				return []ocrtracks.Record{{File: f, Track: 3, Lang: "eng", State: domain.OCRReady}}
			}
			return nil
		},
		SRT: func(f domain.OCRFile, track int64) ([]byte, domain.OCRState, error) {
			if f == laptopFile && track == 3 {
				return []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n\n"), domain.OCRReady, nil
			}
			return nil, "", ocrtracks.ErrNotFound
		},
		Allow: func(client string) bool { allowed[client]++; return allowed[client] <= 5 },
		Request: func(session, client string, track int64) (domain.OCRState, error) {
			if session != "s1" || client != "laptop" {
				return "", playbacksession.ErrNotFound
			}
			if track > 255 {
				return "", ocrtracks.ErrTrackNumber
			}
			requested = append(requested, session)
			if len(requested) > 1 {
				return "", ocrtracks.ErrBusy
			}
			return domain.OCRWorking, nil
		},
		SessionFile: func(session, client string) (domain.OCRFile, bool) {
			return laptopFile, session == "s1" && client == "laptop"
		},
		PlayingFile: func(client string) (domain.OCRFile, bool) { return tvFile, client == "tv" },
	})
	return h, &requested
}

func do(t *testing.T, h echo.HandlerFunc, method, target, client, body string, params ...string) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("X-Seanime-Client-Id", client)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if len(params) == 2 {
		c.SetParamNames(params[0])
		c.SetParamValues(params[1])
	}
	require.NoError(t, h(c))
	return rec
}

// An OCR track id ("ocr-3") is resolved through the caller's own playback: its session's file,
// else its direct play's; another viewer's session or file gives nothing (plan §8.4).
func TestOCRTrackIDsResolvedPerSession(t *testing.T) {
	h, _ := ocrHandler(t)
	rec := do(t, h.HandleGetOCRTrack, http.MethodGet, "/api/v1/playback/ocr/ocr-3.srt?session=s1", "laptop", "", "trackId", "ocr-3.srt")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Hello")
	require.Equal(t, "ready", rec.Header().Get("X-OCR-State"))
	require.Contains(t, rec.Header().Get("Content-Type"), "application/x-subrip")

	for _, c := range []struct{ target, client, id string }{
		{"/api/v1/playback/ocr/ocr-3.srt?session=s1", "tv", "ocr-3.srt"},     // another viewer's session
		{"/api/v1/playback/ocr/ocr-3.srt?session=s9", "laptop", "ocr-3.srt"}, // no such session
		{"/api/v1/playback/ocr/ocr-3.srt", "tv", "ocr-3.srt"},                // tv plays another file
		{"/api/v1/playback/ocr/ocr-4.srt?session=s1", "laptop", "ocr-4.srt"}, // no such track
		{"/api/v1/playback/ocr/x?session=s1", "laptop", "../ocr-3"},          // not an id
	} {
		rec := do(t, h.HandleGetOCRTrack, http.MethodGet, c.target, c.client, "", "trackId", c.id)
		require.Equal(t, http.StatusNotFound, rec.Code, c)
	}

	rec = do(t, h.HandleGetOCRTracks, http.MethodGet, "/api/v1/playback/ocr?session=s1&content=1", "laptop", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var answer struct{ Data []OCRTrack }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer))
	require.Equal(t, []OCRTrack{{ID: "ocr-3", Track: 3, Language: "eng", Name: "English (OCR, automatic)", Kind: "text",
		Automatic: true, State: "ready", Content: "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n"}}, answer.Data)
	rec = do(t, h.HandleGetOCRTracks, http.MethodGet, "/api/v1/playback/ocr", "tv", "")
	require.JSONEq(t, `{"data":[]}`, rec.Body.String(), "tv's file has none")
}

// "Recognise this track now" is for the caller's own session, one running per session, 5 a minute
// per client; the refusals are 429 with retryable (plan §8.4).
func TestOCRRequestLimits(t *testing.T) {
	h, requested := ocrHandler(t)
	rec := do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "laptop", `{"sessionId":"s1","track":3}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"data":{"id":"ocr-3","track":3,"language":"","name":"","kind":"text","automatic":true,"state":"working"}}`, rec.Body.String())

	rec = do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "laptop", `{"sessionId":"s1","track":3}`)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, "one running OCR per session")
	require.Contains(t, rec.Body.String(), `"retryable":true`)

	rec = do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "tv", `{"sessionId":"s1","track":3}`)
	require.Equal(t, http.StatusNotFound, rec.Code, "another viewer's session")

	rec = do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "laptop", `{"sessionId":"s1","track":257}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, "a track number the OCR can't read")
	require.Contains(t, rec.Body.String(), "OCR_TRACK")

	for range 2 {
		do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "laptop", `{"sessionId":"s1","track":3}`)
	}
	rec = do(t, h.HandleRequestOCR, http.MethodPost, "/api/v1/playback/ocr", "laptop", `{"sessionId":"s1","track":3}`)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, "the sixth request in a minute")
	require.Contains(t, rec.Body.String(), "OCR_RATE_LIMITED")
	require.Len(t, *requested, 4, "the sixth didn't reach the OCR (track 257 was refused before being queued)")
}

// A session's answer lists its file's OCR tracks next to the file's own subtitles.
func TestPlaybackSessionListsOCRTracks(t *testing.T) {
	h, _ := ocrHandler(t)
	out := h.withOCRTracks(PlaybackSession{SubtitleTracks: []PlaybackSubtitleTrack{{Track: 3, Language: "eng", Kind: "image"}}}, laptopFile)
	require.Equal(t, []PlaybackSubtitleTrack{
		{Track: 3, Language: "eng", Kind: "image"},
		{Track: 3, Language: "eng", Name: "English (OCR, automatic)", Kind: "text", ID: "ocr-3", Automatic: true, State: "ready"},
	}, out.SubtitleTracks)
	require.Len(t, h.withOCRTracks(PlaybackSession{}, tvFile).SubtitleTracks, 0)
}
