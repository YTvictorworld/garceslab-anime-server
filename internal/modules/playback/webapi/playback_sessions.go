package webapi

import (
	"errors"
	"net/http"
	"strings"

	"seanime/internal/modules/playback/application/playbacksession"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// The playback sessions' routes (#100, plan §8.4, step 10): a browser's repackaged stream. The
// session's own routes need the viewer that opened it (its client id); the HLS routes take the
// session's token (playtoken: bound to the session, the viewer and these paths), since a video
// element or hls.js sends no API header.

// SetPlaybackSessions gives the handler the playback sessions (nil: the routes answer 404).
func (h *Handler) SetPlaybackSessions(s *playbacksession.Service) { h.playback = s }

// ConversionStatus is what the admin settings show about video conversion (#100, plan §4.3/§4.4).
type ConversionStatus struct {
	Ready   bool   `json:"ready"`
	Message string `json:"message"`
	Encoder string `json:"encoder"`
	GPU     string `json:"gpu"`
	Driver  string `json:"driver"`
	// MaxSimultaneousConversions is the current limit (0: conversion off); Running how many
	// conversions hold a slot now.
	MaxSimultaneousConversions int  `json:"maxSimultaneousConversions"`
	Running                    int  `json:"running"`
	TooHot                     bool `json:"tooHot"`
	// The temperatures the heat guard decides from (°C, medians; Known false: not read yet).
	CPUTemperature      float64 `json:"cpuTemperature"`
	CPUTemperatureKnown bool    `json:"cpuTemperatureKnown"`
	GPUTemperature      float64 `json:"gpuTemperature"`
	GPUTemperatureKnown bool    `json:"gpuTemperatureKnown"`
	// Guide is the hint next to the limit's field.
	Guide string `json:"guide"`
}

// SetConversionStatus gives the handler the conversion status (nil: the route answers 404).
func (h *Handler) SetConversionStatus(f func() ConversionStatus) { h.conversionStatus = f }

// HandleGetConversionStatus
//
//	@summary returns whether the server can convert video, and its limit and temperatures.
//	@desc The video converter's self-check (run at start and when the settings change), for the admin settings.
//	@returns webapi.ConversionStatus
//	@route /api/v1/playback/conversion [GET]
func (h *Handler) HandleGetConversionStatus(c echo.Context) error {
	if h.conversionStatus == nil {
		return c.NoContent(http.StatusNotFound)
	}
	return httpx.Data(c, h.conversionStatus())
}

func (h *Handler) playbackSessionRoutes(v1 *echo.Group) {
	v1.GET("/playback/conversion", h.HandleGetConversionStatus)
	v1.GET("/playback/network", h.HandleGetPlaybackNetwork)
	v1.GET("/playback/sessions/:id", h.HandleGetPlaybackSession)
	v1.PATCH("/playback/sessions/:id", h.HandlePatchPlaybackSession)
	v1.DELETE("/playback/sessions/:id", h.HandleDeletePlaybackSession)
	v1.GET("/playback/hls/:id/*", h.HandlePlaybackHLS)
	h.playbackOCRRoutes(v1)
}

// PlaybackNetwork is where the server sees the device connecting from.
type PlaybackNetwork struct {
	// Network is "lan", "tailnet" or "internet" (the default quality's split: home is the LAN).
	Network string `json:"network"`
}

// HandleGetPlaybackNetwork
//
//	@summary returns where the server sees this device connecting from (lan, tailnet or internet).
//	@desc The browser's player reads it during direct play, which has no playback session telling it: a quality picked there is remembered for this network, and the original stalling restarts on Auto only when Original wasn't picked here.
//	@returns webapi.PlaybackNetwork
//	@route /api/v1/playback/network [GET]
func (h *Handler) HandleGetPlaybackNetwork(c echo.Context) error {
	return httpx.Data(c, PlaybackNetwork{Network: string(domain.ParseNetwork(h.requestNetwork(c)))})
}

// PlaybackDecisionVideo is the video's plan in a playback session's answer.
type PlaybackDecisionVideo struct {
	Action string   `json:"action"`
	Codec  string   `json:"codec"`
	Tiers  []string `json:"tiers,omitempty"`
}

// PlaybackDecisionAudio is the chosen audio track's plan.
type PlaybackDecisionAudio struct {
	Action   string `json:"action"`
	Track    int64  `json:"track"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels"`
}

// PlaybackAudioTrack is one audio track of the file.
type PlaybackAudioTrack struct {
	Track    int64  `json:"track"`
	Language string `json:"language,omitempty"`
	Name     string `json:"name,omitempty"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels"`
	Default  bool   `json:"default"`
}

// PlaybackSubtitleTrack is one subtitle track of the file.
type PlaybackSubtitleTrack struct {
	Track    int64  `json:"track"`
	Language string `json:"language,omitempty"`
	Name     string `json:"name,omitempty"`
	Kind     string `json:"kind"`
	Forced   bool   `json:"forced,omitempty"`
	// An OCR track (#100 §5): its id ("ocr-3", Track is the image track it reads), automatic,
	// and its state (working, ready, failed).
	ID        string `json:"id,omitempty"`
	Automatic bool   `json:"automatic,omitempty"`
	State     string `json:"state,omitempty"`
}

// PlaybackSession is a playback session as its viewer sees it (plan §8.3).
type PlaybackSession struct {
	SessionID         string                  `json:"sessionId"`
	Path              string                  `json:"path"`
	Quality           string                  `json:"quality"`
	Qualities         []string                `json:"qualities"`
	Video             PlaybackDecisionVideo   `json:"video"`
	Audio             PlaybackDecisionAudio   `json:"audio"`
	Reasons           []string                `json:"reasons"`
	Notice            string                  `json:"notice"`
	SourceBitrateKbps int                     `json:"sourceBitrateKbps"`
	PlayURL           string                  `json:"playUrl"`
	Network           string                  `json:"network"`
	AudioTracks       []PlaybackAudioTrack    `json:"audioTracks"`
	SubtitleTracks    []PlaybackSubtitleTrack `json:"subtitleTracks"`
}

func playbackSessionAnswer(v playbacksession.View) PlaybackSession {
	d := v.Decision
	out := PlaybackSession{
		SessionID:         v.SessionID,
		Path:              string(d.Path),
		Quality:           string(d.Quality),
		Video:             PlaybackDecisionVideo{Action: string(d.Video.Action), Codec: string(d.Video.Codec)},
		Audio:             PlaybackDecisionAudio{Action: string(d.Audio.Action), Track: d.Audio.Track, Codec: string(d.Audio.Codec), Channels: d.Audio.Channels},
		Reasons:           append([]string{}, d.Reasons...),
		Notice:            v.Notice,
		SourceBitrateKbps: d.SourceBitrateKbps,
		PlayURL:           v.PlayURL,
		Network:           string(v.Network),
		Qualities:         []string{},
		AudioTracks:       []PlaybackAudioTrack{},
		SubtitleTracks:    []PlaybackSubtitleTrack{},
	}
	for _, q := range d.Qualities {
		out.Qualities = append(out.Qualities, string(q))
	}
	for _, t := range d.Video.Tiers {
		out.Video.Tiers = append(out.Video.Tiers, string(t.Quality))
	}
	for _, a := range v.Source.Audio {
		out.AudioTracks = append(out.AudioTracks, PlaybackAudioTrack{Track: a.Track, Language: a.Language, Name: a.Name,
			Codec: string(a.Codec), Channels: a.Channels, Default: a.Default})
	}
	for _, s := range v.Source.Subtitles {
		out.SubtitleTracks = append(out.SubtitleTracks, PlaybackSubtitleTrack{Track: s.Track, Language: s.Language, Name: s.Name,
			Kind: string(s.Kind), Forced: s.Forced})
	}
	return out
}

// playbackOrEnded returns the sessions and the caller's client id, or answers SESSION_ENDED on a
// server without them.
func (h *Handler) playbackOrEnded(c echo.Context) (*playbacksession.Service, string, bool) {
	if h.playback == nil {
		_ = httpx.Error(c, &playbacksession.Error{Code: playbacksession.CodeSessionEnded, Status: http.StatusNotFound,
			Message: "This playback ended. Press play again.", Err: playbacksession.ErrSessionEnded})
		return nil, "", false
	}
	return h.playback, h.requestClientID(c, ""), true
}

// HandleGetPlaybackSession
//
//	@summary returns a playback session: its decision, reasons, notice and a fresh link.
//	@desc It keeps the session alive (a paused player asks it every 30 s).
//	@returns webapi.PlaybackSession
//	@param id - string - true - "The session id"
//	@route /api/v1/playback/sessions/{id} [GET]
func (h *Handler) HandleGetPlaybackSession(c echo.Context) error {
	svc, clientID, ok := h.playbackOrEnded(c)
	if !ok {
		return nil
	}
	v, err := svc.Get(c.Param("id"), clientID)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, h.withOCRTracks(playbackSessionAnswer(v), v.File))
}

// HandlePatchPlaybackSession
//
//	@summary changes a playback session's audio track or quality.
//	@desc The server decides again for the same file and device; the answer has the new link. originalStalled: Auto's original stalled in the player, so Auto converts from now on in this session.
//	@returns webapi.PlaybackSession
//	@param id - string - true - "The session id"
//	@route /api/v1/playback/sessions/{id} [PATCH]
func (h *Handler) HandlePatchPlaybackSession(c echo.Context) error {
	type body struct {
		AudioTrack      *int64  `json:"audioTrack"`
		Quality         *string `json:"quality"`
		OriginalStalled *bool   `json:"originalStalled"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}
	svc, clientID, ok := h.playbackOrEnded(c)
	if !ok {
		return nil
	}
	v, err := svc.Patch(c.Request().Context(), c.Param("id"), clientID, playbacksession.PatchRequest{AudioTrack: b.AudioTrack, Quality: b.Quality, OriginalStalled: b.OriginalStalled != nil && *b.OriginalStalled})
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, h.withOCRTracks(playbackSessionAnswer(v), v.File))
}

// HandleDeletePlaybackSession
//
//	@summary ends a playback session (the player closed).
//	@returns bool
//	@param id - string - true - "The session id"
//	@route /api/v1/playback/sessions/{id} [DELETE]
func (h *Handler) HandleDeletePlaybackSession(c echo.Context) error {
	svc, clientID, ok := h.playbackOrEnded(c)
	if !ok {
		return nil
	}
	if err := svc.Delete(c.Param("id"), clientID); err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, true)
}

// HandlePlaybackHLS
//
//	@summary serves a playback session's playlists and segments.
//	@desc master.m3u8, {quality}/index.m3u8, {quality}/segment-{n}.ts, audio/{track}/index.m3u8 and audio/{track}/segment-{n}.ts, with the session's token.
//	@returns string
//	@param id - string - true - "The session id"
//	@route /api/v1/playback/hls/{id}/* [GET]
func (h *Handler) HandlePlaybackHLS(c echo.Context) error {
	// The same check as the direct stream's bytes: may this request consume media.
	if err := h.guardMediaConsumption(c); err != nil {
		return nil
	}
	svc, clientID, ok := h.playbackOrEnded(c)
	if !ok {
		return nil
	}
	// A native HLS player (the TV's) names no client: the session's token then stands for its
	// own viewer (Serve). A request that names one must be that viewer.
	if h.ports.PresentedClientID != nil {
		clientID = h.ports.PresentedClientID(c)
	}
	answer, err := svc.Serve(c.Request().Context(), playbacksession.HLSRequest{
		SessionID: c.Param("id"),
		ClientID:  clientID,
		Token:     c.QueryParam("token"),
		Path:      c.Request().URL.Path,
		Rest:      c.Param("*"),
	})
	if errors.Is(err, playbacksession.ErrNotFound) {
		return c.NoContent(http.StatusNotFound)
	}
	if err != nil {
		return httpx.Error(c, err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	if answer.File != "" {
		c.Response().Header().Set("Content-Type", "video/mp2t")
		return c.File(answer.File)
	}
	return c.Blob(http.StatusOK, "application/vnd.apple.mpegurl", []byte(answer.Playlist))
}

// clientProfileToDomain maps the profile a client sent (the domain keeps only the names it knows).
func clientProfileToDomain(b *playback.ClientProfileBody) *domain.ClientProfile {
	if b == nil {
		return nil
	}
	p := &domain.ClientProfile{
		Preset: strings.TrimSpace(b.Preset), Model: b.Model, MaxHeight: b.MaxHeight, BandwidthKbps: b.BandwidthKbps,
		HLS: domain.HLSSupport(b.HLS), SelectsAudioTrack: b.SelectsAudioTrack,
		Subtitles: domain.SubtitleSupport{Text: b.Subtitles.Text, ASS: b.Subtitles.ASS, Image: b.Subtitles.Image},
	}
	for _, c := range b.Containers {
		p.Containers = append(p.Containers, domain.Container(c))
	}
	for _, v := range b.Video {
		vs := domain.VideoSupport{Codec: domain.VideoCodec(v.Codec), MaxBitDepth: v.MaxBitDepth}
		for _, pr := range v.Profiles {
			vs.Profiles = append(vs.Profiles, domain.VideoProfile(pr))
		}
		p.Video = append(p.Video, vs)
	}
	for _, a := range b.Audio {
		p.Audio = append(p.Audio, domain.AudioSupport{Codec: domain.AudioCodec(a.Codec), MaxChannels: a.MaxChannels})
	}
	return p
}

// withOCRTracks adds the session's file's OCR tracks to its track list (#100 §5).
func (h *Handler) withOCRTracks(out PlaybackSession, file domain.OCRFile) PlaybackSession {
	if h.ocr == nil || h.ocr.Tracks == nil || !file.Valid() {
		return out
	}
	for _, t := range ocrTracksOf(h.ocr.Tracks(file)) {
		out.SubtitleTracks = append(out.SubtitleTracks, PlaybackSubtitleTrack{Track: t.Track, Language: t.Language,
			Name: t.Name, Kind: t.Kind, ID: t.ID, Automatic: true, State: t.State})
	}
	return out
}
