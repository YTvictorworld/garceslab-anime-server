package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"seanime/internal/modules/playback/application/playbacksession"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// The profile a browser sends (plan §8.2) reaches the decision as the domain's profile.
func TestClientProfileBody(t *testing.T) {
	var b playback.ClientProfileBody
	require.NoError(t, json.Unmarshal([]byte(`{"preset":"browser","containers":["mkv","mp4","hls-ts"],
		"video":[{"codec":"h264","maxBitDepth":8,"profiles":["main","high"]},{"codec":"hevc","maxBitDepth":10}],
		"audio":[{"codec":"aac","maxChannels":6},{"codec":"opus","maxChannels":2}],
		"subtitles":{"text":true,"ass":true,"image":true},"maxHeight":1080,"bandwidthKbps":3800,"hls":"mse"}`), &b))
	p := clientProfileToDomain(&b)
	require.Equal(t, domain.PresetBrowser, p.Preset)
	require.Equal(t, []domain.Container{domain.ContainerMatroska, domain.ContainerMP4, domain.ContainerHLSTS}, p.Containers)
	require.Equal(t, domain.VideoH264, p.Video[0].Codec)
	require.Equal(t, []domain.VideoProfile{"main", "high"}, p.Video[0].Profiles)
	require.Equal(t, 10, p.Video[1].MaxBitDepth)
	require.Equal(t, domain.AudioSupport{Codec: domain.AudioOpus, MaxChannels: 2}, p.Audio[1])
	require.True(t, p.Subtitles.Image)
	require.Equal(t, 3800, p.BandwidthKbps)
	require.Equal(t, domain.HLSMSE, p.HLS)
	resolved, err := domain.ResolveClientProfile(*p)
	require.NoError(t, err)
	require.True(t, resolved.PlaysHLS())
	require.Nil(t, clientProfileToDomain(nil), "old clients send none")
}

// A session's answer (plan §8.3): never null lists, the decision's plan and the file's tracks.
func TestPlaybackSessionAnswer(t *testing.T) {
	v := playbacksession.View{
		SessionID: "s1",
		Decision: domain.Decision{Path: domain.PathAudio, Quality: domain.QualityOriginal,
			Qualities: []domain.Quality{domain.QualityOriginal},
			Video:     domain.VideoPlan{Action: domain.ActionCopy, Codec: domain.VideoH264},
			Audio:     domain.AudioPlan{Action: domain.ActionEncode, Track: 2, Codec: domain.AudioAAC, Channels: 6, BitrateKbps: 384},
			Reasons:   []string{"The audio is E-AC-3; the server converts it to AAC"}, SourceBitrateKbps: 8800},
		PlayURL: "/api/v1/playback/hls/s1/master.m3u8?token=T&r=0",
		Network: domain.NetworkTailnet,
		Source: domain.Source{Duration: time.Minute,
			Audio:     []domain.AudioStream{{Track: 2, Codec: domain.AudioEAC3, Channels: 6, Language: "jpn", Default: true}},
			Subtitles: []domain.SubtitleStream{{Track: 3, Kind: domain.SubtitleImage, Language: "eng"}}},
	}
	b, err := json.Marshal(playbackSessionAnswer(v))
	require.NoError(t, err)
	require.JSONEq(t, `{"sessionId":"s1","path":"audio","quality":"original","qualities":["original"],
		"video":{"action":"copy","codec":"h264"},"audio":{"action":"encode","track":2,"codec":"aac","channels":6},
		"reasons":["The audio is E-AC-3; the server converts it to AAC"],"notice":"","sourceBitrateKbps":8800,
		"playUrl":"/api/v1/playback/hls/s1/master.m3u8?token=T&r=0","network":"tailnet",
		"audioTracks":[{"track":2,"language":"jpn","codec":"eac3","channels":6,"default":true}],
		"subtitleTracks":[{"track":3,"language":"eng","kind":"image"}]}`, string(b))
}

// The HLS route has the direct stream's media consumption check: a request that may not consume
// media is refused before the session is looked at.
func TestPlaybackHLSChecksMediaConsumption(t *testing.T) {
	asked := false
	h := NewHandler(nil, nil, Ports{MediaConsumptionGuard: func(c echo.Context) error {
		asked = true
		_ = c.NoContent(http.StatusForbidden)
		return errors.New("no")
	}})
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/api/v1/playback/hls/s1/master.m3u8?token=x", nil), rec)
	require.NoError(t, h.HandlePlaybackHLS(c))
	require.True(t, asked)
	require.Equal(t, http.StatusForbidden, rec.Code)
}
