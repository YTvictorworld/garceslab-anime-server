package webapi

import (
	"errors"
	"net/http"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// The OCR routes (#100, plan §8.4): a viewer's OCR tracks of image subtitles, their text, and
// "recognise this track now" for a track of its own playback session.

// OCRPort is what the OCR routes use (the module builds it).
type OCRPort struct {
	Tracks func(file domain.OCRFile) []ocrtracks.Record
	SRT    func(file domain.OCRFile, track int64) ([]byte, domain.OCRState, error)
	// Allow counts a client's OCR request (5 a minute).
	Allow func(clientID string) bool
	// Request asks for the OCR of a track of the client's session (checked against its tracks).
	Request func(sessionID, clientID string, track int64) (domain.OCRState, error)
	// SessionFile and PlayingFile are the client's session's file and the file its direct play
	// plays.
	SessionFile func(sessionID, clientID string) (domain.OCRFile, bool)
	PlayingFile func(clientID string) (domain.OCRFile, bool)
}

// SetOCR gives the handler the OCR (nil: the routes answer 404).
func (h *Handler) SetOCR(p *OCRPort) { h.ocr = p }

// OCRTrack is an OCR track in the players' track lists (plan §8.3).
type OCRTrack struct {
	ID        string `json:"id"`
	Track     int64  `json:"track"`
	Language  string `json:"language"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Automatic bool   `json:"automatic"`
	State     string `json:"state"`
	// Content is the track's SRT when asked for (content=1).
	Content string `json:"content,omitempty"`
}

func ocrTracksOf(records []ocrtracks.Record) []OCRTrack {
	out := make([]OCRTrack, 0, len(records))
	for _, r := range records {
		out = append(out, OCRTrack{ID: domain.OCRTrackID(r.Track), Track: r.Track, Language: domain.OCRTrackLanguage(r.Lang),
			Name: domain.OCRTrackName(r.Lang), Kind: "text", Automatic: true, State: string(r.State)})
	}
	return out
}

func (h *Handler) playbackOCRRoutes(v1 *echo.Group) {
	v1.GET("/playback/ocr", h.HandleGetOCRTracks)
	v1.POST("/playback/ocr", h.HandleRequestOCR)
	v1.GET("/playback/ocr/:trackId", h.HandleGetOCRTrack)
}

// ocrFile is the file a request's OCR tracks belong to: its session's (?session=), else the file
// its direct play plays.
func (h *Handler) ocrFile(c echo.Context) (domain.OCRFile, bool) {
	clientID := h.requestClientID(c, "")
	if clientID == "" || h.ocr == nil {
		return domain.OCRFile{}, false
	}
	if id := c.QueryParam("session"); id != "" {
		if h.ocr.SessionFile == nil {
			return domain.OCRFile{}, false
		}
		return h.ocr.SessionFile(id, clientID)
	}
	if h.ocr.PlayingFile == nil {
		return domain.OCRFile{}, false
	}
	return h.ocr.PlayingFile(clientID)
}

// HandleGetOCRTracks
//
//	@summary returns the OCR tracks of the caller's playback.
//	@desc The file of its playback session (session query parameter), else of its direct play. Each track's state is working, ready or failed; with content=1 each track carries its SRT so far.
//	@returns []webapi.OCRTrack
//	@route /api/v1/playback/ocr [GET]
func (h *Handler) HandleGetOCRTracks(c echo.Context) error {
	file, ok := h.ocrFile(c)
	if !ok {
		return httpx.Data(c, []OCRTrack{})
	}
	tracks := ocrTracksOf(h.ocr.Tracks(file))
	if c.QueryParam("content") == "1" {
		for i := range tracks {
			if srt, _, err := h.ocr.SRT(file, tracks[i].Track); err == nil {
				tracks[i].Content = string(srt)
			}
		}
	}
	return httpx.Data(c, tracks)
}

// HandleGetOCRTrack
//
//	@summary returns an OCR track's text (SRT).
//	@desc What is recognised so far while the track is being worked on (the X-OCR-State header says working, ready or failed). The id ("ocr-3" or "ocr-3.srt") is resolved through the caller's own playback, so another file's track is not found.
//	@returns string
//	@param trackId - string - true - "The OCR track's id"
//	@route /api/v1/playback/ocr/{trackId} [GET]
func (h *Handler) HandleGetOCRTrack(c echo.Context) error {
	track, ok := domain.ParseOCRTrackID(c.Param("trackId"))
	if !ok {
		return c.NoContent(http.StatusNotFound)
	}
	file, ok := h.ocrFile(c)
	if !ok {
		return c.NoContent(http.StatusNotFound)
	}
	srt, state, err := h.ocr.SRT(file, track)
	if err != nil {
		return c.NoContent(http.StatusNotFound)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("X-OCR-State", string(state))
	return c.Blob(http.StatusOK, "application/x-subrip; charset=utf-8", srt)
}

// HandleRequestOCR
//
//	@summary asks for the OCR of an image subtitle track of the caller's playback session.
//	@desc One running OCR per session and at most 5 requests a minute per client (429 with retryable). The track must be an image track of the session's own file.
//	@returns webapi.OCRTrack
//	@route /api/v1/playback/ocr [POST]
func (h *Handler) HandleRequestOCR(c echo.Context) error {
	type body struct {
		SessionID string `json:"sessionId"`
		Track     int64  `json:"track"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}
	if h.ocr == nil || h.ocr.Request == nil {
		return c.NoContent(http.StatusNotFound)
	}
	clientID := h.requestClientID(c, "")
	if !h.ocr.Allow(clientID) {
		return httpx.Error(c, ocrRateLimited(ocrtracks.ErrRateLimited))
	}
	state, err := h.ocr.Request(b.SessionID, clientID, b.Track)
	switch {
	case errors.Is(err, ocrtracks.ErrBusy):
		return httpx.Error(c, ocrRateLimited(err))
	case errors.Is(err, playbacksession.ErrNotFound):
		return c.NoContent(http.StatusNotFound)
	case errors.Is(err, ocrtracks.ErrRetryLater):
		return httpx.Error(c, &playbacksession.Error{Code: "OCR_RETRY_LATER", Status: http.StatusConflict,
			Message: "Text couldn't be read from this subtitle track lately. It is tried again later.", Err: err})
	case errors.Is(err, ocrtracks.ErrTrackNumber):
		return httpx.Error(c, &playbacksession.Error{Code: "OCR_TRACK", Status: http.StatusBadRequest,
			Message: "Text can't be read from this subtitle track.", Err: err})
	case err != nil:
		return httpx.Error(c, err)
	}
	return httpx.Data(c, OCRTrack{ID: domain.OCRTrackID(b.Track), Track: b.Track, Kind: "text", Automatic: true, State: string(state)})
}

func ocrRateLimited(err error) error {
	return &playbacksession.Error{Code: "OCR_RATE_LIMITED", Status: http.StatusTooManyRequests, Retryable: true,
		Message: "Text from image subtitles was asked for too often. Try again in a minute.", Err: err}
}
