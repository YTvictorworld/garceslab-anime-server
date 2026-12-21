// Package webapi holds the subtitle translation module's HTTP handlers (/api/v1/subtranslate/…).
// Every route needs a profile (the /api/v1 group's middleware); the TV and the web use them.
package webapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/translate"
	"seanime/internal/shared/httpx"
)

// Handler serves the module's endpoints.
type Handler struct {
	svc *application.Service
	// clientID returns the device id of a request (the websocket client id the TV sends).
	clientID func(c echo.Context) string
}

// NewHandler returns the handlers. clientID reads the device id of a request (nil: the
// "X-Seanime-Client-Id" header).
func NewHandler(svc *application.Service, clientID func(c echo.Context) string) *Handler {
	if clientID == nil {
		clientID = func(c echo.Context) string { return c.Request().Header.Get("X-Seanime-Client-Id") }
	}
	return &Handler{svc: svc, clientID: clientID}
}

// Routes adds the routes to the /api/v1 group.
func (h *Handler) Routes(v1 *echo.Group) {
	g := v1.Group("/subtranslate")
	g.GET("/status", h.HandleGetSubtitleTranslationStatus)
	g.GET("/jobs", h.HandleListSubtitleTranslationJobs)
	g.POST("/jobs", h.HandleCreateSubtitleTranslationJob)
	g.GET("/jobs/:id", h.HandleGetSubtitleTranslationJob)
	g.GET("/jobs/:id/lines", h.HandleGetSubtitleTranslationLines)
	g.GET("/jobs/:id/file", h.HandleGetSubtitleTranslationFile)
	g.POST("/jobs/:id/position", h.HandleSetSubtitleTranslationPosition)
	g.POST("/jobs/:id/retry", h.HandleRetrySubtitleTranslationJob)
	g.POST("/jobs/:id/cancel", h.HandleCancelSubtitleTranslationJob)
	g.DELETE("/jobs/:id", h.HandleDeleteSubtitleTranslationJob)
	g.GET("/settings", h.HandleGetSubtitleTranslationSettings)
	g.PATCH("/settings", h.HandleSaveSubtitleTranslationSettings)
	g.GET("/info", h.HandleGetSubtitleTranslationInfo)
	g.POST("/test", h.HandleTestSubtitleTranslationServer)
	g.GET("/glossary/:mediaId", h.HandleGetSubtitleTranslationGlossary)
	g.PUT("/glossary/:mediaId", h.HandleSaveSubtitleTranslationGlossary)
	g.GET("/airing", h.HandleListSubtitleTranslationAiring)
	g.POST("/airing/:id/check", h.HandleCheckSubtitleTranslationAiring)
	g.POST("/airing/:id/cancel", h.HandleCancelSubtitleTranslationAiring)
}

func profileID(c echo.Context) int64 { return profiles.IDFromContext(c.Request().Context()) }

func coded(status int, code, msg string) error {
	return &httpx.CodedError{Status: status, Code: code, Message: msg}
}

func notFound(err error) error {
	if errors.Is(err, application.ErrNotFound) {
		return coded(http.StatusNotFound, "NOT_FOUND", "translation not found")
	}
	return err
}

func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (h *Handler) jobID(c echo.Context) (string, error) {
	id := c.Param("id")
	if !validID(id) {
		return "", coded(http.StatusBadRequest, "BAD_ID", "bad translation id")
	}
	return id, nil
}

// HandleGetSubtitleTranslationStatus
//
//	@summary returns the subtitle translation state of a file, without starting anything.
//	@desc state is disabled, offline, has-spanish, no-source, none, queued, extracting, translating, ready, failed or cancelled; with a job, the generated track (number 90001, title, header).
//	@route /api/v1/subtranslate/status [GET]
//	@param provider - string - true - "debrid service id"
//	@param infoHash - string - true - "release info hash"
//	@param fileId - string - true - "file id in the release"
//	@param filePath - string - false - "file path in the release"
//	@param mediaId - int - false - "AniList id"
//	@param episode - int - false - "episode number"
//	@returns subtranslate.JobStatus
func (h *Handler) HandleGetSubtitleTranslationStatus(c echo.Context) error {
	req, err := fileRequest(c.QueryParam("provider"), c.QueryParam("infoHash"), c.QueryParam("fileId"), c.QueryParam("filePath"))
	if err != nil {
		return httpx.Error(c, err)
	}
	req.ProfileID, req.ClientID = profileID(c), h.clientID(c)
	req.MediaID, _ = strconv.Atoi(c.QueryParam("mediaId"))
	req.Episode, _ = strconv.Atoi(c.QueryParam("episode"))
	return httpx.Data(c, h.svc.FileStatus(c.Request().Context(), req))
}

func fileRequest(provider, infoHash, fileID, filePath string) (subtranslate.FileRequest, error) {
	if strings.TrimSpace(provider) == "" || strings.TrimSpace(infoHash) == "" || strings.TrimSpace(fileID) == "" {
		return subtranslate.FileRequest{}, coded(http.StatusBadRequest, "BAD_FILE", "provider, infoHash and fileId are required")
	}
	if filePath == "" {
		filePath = fileID
	}
	return subtranslate.FileRequest{Provider: provider, InfoHash: infoHash, FileID: fileID, FilePath: filePath, Position: -1}, nil
}

// HandleCreateSubtitleTranslationJob
//
//	@summary starts (or joins) the translation of a file: "Translate now".
//	@desc 409 HAS_SPANISH when the file has Spanish subtitles, 422 NO_SOURCE when it has no text subtitles, 503 OFFLINE when the translation server is down, 403 DISABLED when the service is off.
//	@route /api/v1/subtranslate/jobs [POST]
//	@returns subtranslate.JobStatus
func (h *Handler) HandleCreateSubtitleTranslationJob(c echo.Context) error {
	type body struct {
		MediaID  int      `json:"mediaId"`
		Episode  int      `json:"episode"`
		Provider string   `json:"provider"`
		InfoHash string   `json:"infoHash"`
		FileID   string   `json:"fileId"`
		FilePath string   `json:"filePath"`
		Reason   string   `json:"reason"` // "manual" (default) or "playing"
		Position *float64 `json:"position"`
		Preset   string   `json:"preset"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, coded(http.StatusBadRequest, "BAD_BODY", "bad request body"))
	}
	req, err := fileRequest(b.Provider, b.InfoHash, b.FileID, b.FilePath)
	if err != nil {
		return httpx.Error(c, err)
	}
	req.ProfileID, req.ClientID, req.MediaID, req.Episode = profileID(c), h.clientID(c), b.MediaID, b.Episode
	if b.Position != nil {
		req.Position = *b.Position
	}
	reason := domain.ReasonManual
	if b.Reason == string(domain.ReasonPlaying) {
		reason = domain.ReasonPlaying
	}
	if b.Preset != "" {
		if _, err := translate.PresetByName(b.Preset); err != nil {
			return httpx.Error(c, coded(http.StatusBadRequest, "BAD_PRESET", "unknown quality preset"))
		}
	}
	st, err := h.svc.Enqueue(c.Request().Context(), application.EnqueueInput{FileRequest: req, Reason: reason, Preset: b.Preset})
	if err != nil {
		return httpx.Error(c, enqueueError(err))
	}
	return httpx.Data(c, st)
}

// enqueueError turns a failed start into an answer; the underlying error (which can name the
// debrid service or quote its message) never reaches the client.
func enqueueError(err error) error {
	switch {
	case errors.Is(err, application.ErrHasSpanish):
		return coded(http.StatusConflict, "HAS_SPANISH", "this file already has Spanish subtitles")
	case errors.Is(err, application.ErrNoSource):
		return coded(http.StatusUnprocessableEntity, "NO_SOURCE", "this file has no text subtitles to translate from")
	case errors.Is(err, application.ErrOffline):
		return coded(http.StatusServiceUnavailable, "OFFLINE", "the translation server is not available")
	case errors.Is(err, application.ErrDisabled):
		return coded(http.StatusForbidden, "DISABLED", "subtitle translation is off on this server")
	case errors.Is(err, application.ErrTooMany):
		return coded(http.StatusTooManyRequests, "TOO_MANY", "too many translations at once; try again in a moment")
	case errors.Is(err, application.ErrNotFound):
		return coded(http.StatusNotFound, "NOT_FOUND", "translation not found")
	}
	return coded(http.StatusBadGateway, "UNAVAILABLE", "could not read the file's subtitles")
}

// HandleListSubtitleTranslationJobs
//
//	@summary lists the translations (newest first), optionally by status (comma separated).
//	@route /api/v1/subtranslate/jobs [GET]
//	@param status - string - false - "queued,extracting,translating,done,failed,cancelled"
//	@param mediaId - int - false - "only this anime"
//	@returns []subtranslate.Job
func (h *Handler) HandleListSubtitleTranslationJobs(c echo.Context) error {
	var f application.JobFilter
	for _, s := range strings.Split(c.QueryParam("status"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			f.Statuses = append(f.Statuses, domain.JobStatus(s))
		}
	}
	f.MediaID, _ = strconv.Atoi(c.QueryParam("mediaId"))
	f.Limit = 500
	jobs, err := h.svc.ListJobs(c.Request().Context(), f)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, jobs)
}

// HandleGetSubtitleTranslationJob
//
//	@summary returns a translation's state for the asking device.
//	@route /api/v1/subtranslate/jobs/{id} [GET]
//	@param id - string - true - "translation id"
//	@returns subtranslate.JobStatus
func (h *Handler) HandleGetSubtitleTranslationJob(c echo.Context) error {
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	st, err := h.svc.JobStatusFor(c.Request().Context(), id, h.clientID(c))
	if err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, st)
}

// HandleGetSubtitleTranslationLines
//
//	@summary returns the generated track's lines changed after seq (since=0: the whole track).
//	@desc Lines not translated yet come as the original line in italics, semi-transparent ("pending": true), unless gap=none.
//	@route /api/v1/subtranslate/jobs/{id}/lines [GET]
//	@param id - string - true - "translation id"
//	@param since - int - false - "last seq the device has"
//	@param gap - string - false - "source (default) or none"
//	@returns subtranslate.Lines
func (h *Handler) HandleGetSubtitleTranslationLines(c echo.Context) error {
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	since, _ := strconv.ParseInt(c.QueryParam("since"), 10, 64)
	gap := c.QueryParam("gap")
	if gap != "none" {
		gap = "source"
	}
	out, err := h.svc.Lines(c.Request().Context(), id, since, gap)
	if err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, out)
}

// HandleGetSubtitleTranslationFile
//
//	@summary downloads the translated subtitles (.ass or .srt); while it runs, what is ready so far.
//	@route /api/v1/subtranslate/jobs/{id}/file [GET]
//	@param id - string - true - "translation id"
func (h *Handler) HandleGetSubtitleTranslationFile(c echo.Context) error {
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	data, ext, err := h.svc.ResultFile(c.Request().Context(), id)
	if err != nil {
		return httpx.Error(c, notFound(err))
	}
	ctype := "text/x-ssa; charset=utf-8"
	if ext == "srt" {
		ctype = "application/x-subrip; charset=utf-8"
	}
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="translation-%s.%s"`, id[:8], ext))
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.Blob(http.StatusOK, ctype, data)
}

// HandleSetSubtitleTranslationPosition
//
//	@summary tells the server where the device is (on a seek or a pause), so that part is translated first.
//	@route /api/v1/subtranslate/jobs/{id}/position [POST]
//	@param id - string - true - "translation id"
//	@returns bool
func (h *Handler) HandleSetSubtitleTranslationPosition(c echo.Context) error {
	type body struct {
		Position float64 `json:"position"`
		Paused   bool    `json:"paused"`
	}
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	var b body
	if err := c.Bind(&b); err != nil || b.Position < 0 || b.Position > 24*3600 {
		return httpx.Error(c, coded(http.StatusBadRequest, "BAD_BODY", "bad position"))
	}
	if err := h.svc.UpdatePosition(id, h.clientID(c), profileID(c), time.Duration(b.Position*float64(time.Second)), b.Paused); err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, true)
}

// HandleRetrySubtitleTranslationJob
//
//	@summary translates again the lines that stayed in the original language, or the whole file with another quality preset.
//	@route /api/v1/subtranslate/jobs/{id}/retry [POST]
//	@param id - string - true - "translation id"
//	@returns subtranslate.JobStatus
func (h *Handler) HandleRetrySubtitleTranslationJob(c echo.Context) error {
	type body struct {
		Preset string `json:"preset"`
	}
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	var b body
	_ = c.Bind(&b)
	if b.Preset != "" {
		if _, err := translate.PresetByName(b.Preset); err != nil {
			return httpx.Error(c, coded(http.StatusBadRequest, "BAD_PRESET", "unknown quality preset"))
		}
	}
	st, err := h.svc.Retry(c.Request().Context(), id, b.Preset, profileID(c))
	if err != nil {
		return httpx.Error(c, enqueueError(err))
	}
	return httpx.Data(c, st)
}

// HandleCancelSubtitleTranslationJob
//
//	@summary stops a translation (the lines already translated are kept).
//	@route /api/v1/subtranslate/jobs/{id}/cancel [POST]
//	@param id - string - true - "translation id"
//	@returns bool
func (h *Handler) HandleCancelSubtitleTranslationJob(c echo.Context) error {
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	if err := h.svc.Cancel(c.Request().Context(), id); err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, true)
}

// HandleDeleteSubtitleTranslationJob
//
//	@summary deletes a translation and its files.
//	@route /api/v1/subtranslate/jobs/{id} [DELETE]
//	@param id - string - true - "translation id"
//	@returns bool
func (h *Handler) HandleDeleteSubtitleTranslationJob(c echo.Context) error {
	id, err := h.jobID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, true)
}

// HandleGetSubtitleTranslationSettings
//
//	@summary returns the server's translation settings (the API key only as "configured").
//	@route /api/v1/subtranslate/settings [GET]
//	@returns subtranslate.Settings
func (h *Handler) HandleGetSubtitleTranslationSettings(c echo.Context) error {
	return httpx.Data(c, h.svc.Settings())
}

// HandleSaveSubtitleTranslationSettings
//
//	@summary changes the server's translation settings. A new server URL without a new key drops the saved key.
//	@route /api/v1/subtranslate/settings [PATCH]
//	@returns subtranslate.Settings
func (h *Handler) HandleSaveSubtitleTranslationSettings(c echo.Context) error {
	var p subtranslate.SettingsPatch
	if err := c.Bind(&p); err != nil {
		return httpx.Error(c, coded(http.StatusBadRequest, "BAD_BODY", "bad request body"))
	}
	if p.URL != nil && *p.URL != "" && !strings.HasPrefix(*p.URL, "http://") && !strings.HasPrefix(*p.URL, "https://") {
		return httpx.Error(c, coded(http.StatusBadRequest, "BAD_URL", "the server URL must start with http:// or https://"))
	}
	st, err := h.svc.UpdateSettings(c.Request().Context(), p)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, st)
}

// HandleGetSubtitleTranslationInfo
//
//	@summary returns the translation service's live state: online, models, queue, saved translations.
//	@route /api/v1/subtranslate/info [GET]
//	@returns subtranslate.ServiceInfo
func (h *Handler) HandleGetSubtitleTranslationInfo(c echo.Context) error {
	return httpx.Data(c, h.svc.Info(c.Request().Context()))
}

// HandleTestSubtitleTranslationServer
//
//	@summary checks the translation server and translates one sample line.
//	@route /api/v1/subtranslate/test [POST]
//	@returns subtranslate.TestResult
func (h *Handler) HandleTestSubtitleTranslationServer(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 90*time.Second)
	defer cancel()
	return httpx.Data(c, h.svc.TestConnection(ctx))
}

func mediaParam(c echo.Context) (int, error) {
	id, err := strconv.Atoi(c.Param("mediaId"))
	if err != nil || id < 0 {
		return 0, coded(http.StatusBadRequest, "BAD_MEDIA", "bad anime id")
	}
	return id, nil
}

// HandleGetSubtitleTranslationGlossary
//
//	@summary returns an anime's translation glossary (0: the global one).
//	@route /api/v1/subtranslate/glossary/{mediaId} [GET]
//	@param mediaId - int - true - "AniList id, 0 for the global glossary"
//	@returns []subtranslate.GlossaryEntry
func (h *Handler) HandleGetSubtitleTranslationGlossary(c echo.Context) error {
	id, err := mediaParam(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	g, err := h.svc.Glossary(c.Request().Context(), id)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, g)
}

// HandleSaveSubtitleTranslationGlossary
//
//	@summary replaces an anime's translation glossary; locked entries always win.
//	@route /api/v1/subtranslate/glossary/{mediaId} [PUT]
//	@param mediaId - int - true - "AniList id, 0 for the global glossary"
//	@returns []subtranslate.GlossaryEntry
func (h *Handler) HandleSaveSubtitleTranslationGlossary(c echo.Context) error {
	type body struct {
		Entries []subtranslate.GlossaryEntry `json:"entries"`
	}
	id, err := mediaParam(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	var b body
	if err := c.Bind(&b); err != nil || len(b.Entries) > 5000 {
		return httpx.Error(c, coded(http.StatusBadRequest, "BAD_BODY", "bad glossary"))
	}
	if err := h.svc.SaveGlossary(c.Request().Context(), id, b.Entries); err != nil {
		return httpx.Error(c, err)
	}
	g, err := h.svc.Glossary(c.Request().Context(), id)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, g)
}

// HandleListSubtitleTranslationAiring
//
//	@summary lists the episodes waiting to air that will be translated as soon as they come out (the asking profile's; all=true for every profile).
//	@route /api/v1/subtranslate/airing [GET]
//	@param all - bool - false - "every profile"
//	@returns []subtranslate.AiringEntry
func (h *Handler) HandleListSubtitleTranslationAiring(c echo.Context) error {
	pid := profileID(c)
	if c.QueryParam("all") == "true" {
		pid = 0
	}
	out, err := h.svc.ListAiring(c.Request().Context(), pid)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, out)
}

func airingID(c echo.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, coded(http.StatusBadRequest, "BAD_ID", "bad entry id")
	}
	return id, nil
}

// HandleCheckSubtitleTranslationAiring
//
//	@summary checks a waiting episode now ("Check now").
//	@route /api/v1/subtranslate/airing/{id}/check [POST]
//	@param id - int - true - "entry id"
//	@returns subtranslate.AiringEntry
func (h *Handler) HandleCheckSubtitleTranslationAiring(c echo.Context) error {
	id, err := airingID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	e, err := h.svc.CheckAiringNow(c.Request().Context(), id)
	if err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, application.AiringView(e))
}

// HandleCancelSubtitleTranslationAiring
//
//	@summary stops waiting for an episode.
//	@route /api/v1/subtranslate/airing/{id}/cancel [POST]
//	@param id - int - true - "entry id"
//	@returns bool
func (h *Handler) HandleCancelSubtitleTranslationAiring(c echo.Context) error {
	id, err := airingID(c)
	if err != nil {
		return httpx.Error(c, err)
	}
	if err := h.svc.CancelAiring(c.Request().Context(), id); err != nil {
		return httpx.Error(c, notFound(err))
	}
	return httpx.Data(c, true)
}
