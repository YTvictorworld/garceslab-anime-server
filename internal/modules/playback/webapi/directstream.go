package webapi

import (
	"fmt"
	"net/http"
	mkvparser "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/player"
	"seanime/internal/security"
	"seanime/internal/shared/httpx"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
)

// The direct stream routes: play a local file in the client's player (video core or native
// player), serve the current stream's bytes and attachments, and convert subtitles. Refactor step
// S-15 (d) moved them here from internal/handlers; the file keeps its name, so the web's endpoint
// group (DIRECTSTREAM) doesn't change. The access checks (who may consume media, the strict
// filesystem paths) are still the legacy middleware's, through Ports.

// directstreamRoutes adds the direct stream routes.
func (h *Handler) directstreamRoutes(v1 *echo.Group) {
	v1.POST("/directstream/play/localfile", h.HandleDirectstreamPlayLocalFile)
	v1.GET("/directstream/stream", echo.WrapHandler(h.HandleDirectstreamGetStream()))
	v1.HEAD("/directstream/stream", echo.WrapHandler(h.HandleDirectstreamGetStream()))
	v1.GET("/directstream/att/*", h.HandleDirectstreamGetAttachments)
	v1.POST("/directstream/subs/convert-subs", h.HandleDirectstreamConvertSubs)
}

// directStreams returns the direct stream manager (nil: none, as in tests without the module).
func (h *Handler) directStreams() player.DirectStreams {
	if h.ports.DirectStreams == nil {
		return nil
	}
	return h.ports.DirectStreams()
}

// videoCore returns the video core (nil: none).
func (h *Handler) videoCore() player.VideoCore {
	if h.ports.VideoCore == nil {
		return nil
	}
	return h.ports.VideoCore()
}

// guardMediaConsumption answers 403 (and returns an error) when the request may not consume media.
func (h *Handler) guardMediaConsumption(c echo.Context) error {
	if h.ports.MediaConsumptionGuard == nil {
		return nil
	}
	return h.ports.MediaConsumptionGuard(c)
}

// guardStrictFilesystemPath answers 403 (and returns an error) for a path the strict mode refuses.
func (h *Handler) guardStrictFilesystemPath(c echo.Context, path string) error {
	if h.ports.StrictFilesystemPathGuard == nil {
		return nil
	}
	return h.ports.StrictFilesystemPathGuard(c, path)
}

// HandleDirectstreamPlayLocalFile
//
//	@summary request local file stream.
//	@desc This requests a local file stream and returns the media container to start the playback.
//	@returns mediastream.MediaContainer
//	@route /api/v1/directstream/play/localfile [POST]
func (h *Handler) HandleDirectstreamPlayLocalFile(c echo.Context) error {
	if err := h.guardMediaConsumption(c); err != nil {
		return err
	}

	type body struct {
		Path     string `json:"path"`     // The path of the file.
		ClientId string `json:"clientId"` // The session id
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	b.ClientId = h.requestClientID(c, b.ClientId)
	b.Path = util.ResolvePhysicalPath(b.Path)
	if err := h.guardStrictFilesystemPath(c, b.Path); err != nil {
		return err
	}

	lfs, err := h.ports.LocalFiles()
	if err != nil {
		return httpx.Error(c, err)
	}

	return h.directStreams().PlayLocalFile(c.Request().Context(), player.PlayLocalFileOptions{
		ClientId:   b.ClientId,
		Path:       b.Path,
		LocalFiles: lfs,
	})
}

// HandleDirectstreamConvertSubs
//
//	@summary converts subtitles from one format to another.
//	@returns string
//	@route /api/v1/directstream/subs/convert-subs [POST]
func (h *Handler) HandleDirectstreamConvertSubs(c echo.Context) error {
	type body struct {
		Url     string `json:"url"`
		Content string `json:"content"`
		To      string `json:"to"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if b.Url == "" && b.Content == "" {
		return httpx.Error(c, fmt.Errorf("url or content is required"))
	}

	if b.To == "" {
		return httpx.Error(c, fmt.Errorf("to is required"))
	}

	to := mkvparser.SubtitleTypeASS
	switch b.To {
	case "ass":
		to = mkvparser.SubtitleTypeASS
	case "vtt":
		to = mkvparser.SubtitleTypeWEBVTT
	}

	if len(b.Content) > 0 {
		// Convert from content
		ret, err := h.videoCore().ConvertSubsTo(b.Content, mkvparser.SubtitleTypeUnknown, to)
		if err != nil {
			return httpx.Error(c, err)
		}
		return httpx.Data(c, ret)
	}

	// Convert from url
	if err := security.ValidateOutboundUrl(b.Url); err != nil {
		return httpx.StatusError(c, echo.ErrForbidden.Code, err)
	}

	ret, err := h.videoCore().FetchAndConvertSubsTo(b.Url, to)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, ret)
}

func (h *Handler) HandleDirectstreamGetStream() http.Handler {
	// Without the playback module (mobile/, tests) there is no direct stream manager: answer as
	// for no stream.
	var streamHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no stream", http.StatusInternalServerError)
	})
	if ds := h.directStreams(); ds != nil {
		streamHandler = ds.ServeEchoStream()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.ports.MediaConsumptionDenied != nil {
			if err := h.ports.MediaConsumptionDenied(r); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}

		streamHandler.ServeHTTP(w, r)
	})
}

func (h *Handler) HandleDirectstreamGetAttachments(c echo.Context) error {
	if err := h.guardMediaConsumption(c); err != nil {
		return err
	}

	return h.directStreams().ServeEchoAttachments(c)
}
