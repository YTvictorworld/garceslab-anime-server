package playback

// ClientProfileBody is the capability profile a browser sends with its start (#100, plan §8.2):
// what it plays as it is. The server keeps only the names it knows (domain.ResolveClientProfile).
type ClientProfileBody struct {
	Preset            string                 `json:"preset"`
	Model             string                 `json:"model,omitempty"`
	Containers        []string               `json:"containers,omitempty"`
	Video             []ClientProfileVideo   `json:"video,omitempty"`
	Audio             []ClientProfileAudio   `json:"audio,omitempty"`
	Subtitles         ClientProfileSubtitles `json:"subtitles"`
	MaxHeight         int                    `json:"maxHeight,omitempty"`
	BandwidthKbps     int                    `json:"bandwidthKbps,omitempty"`
	HLS               string                 `json:"hls,omitempty"`
	SelectsAudioTrack bool                   `json:"selectsAudioTrack,omitempty"`
}

// ClientProfileVideo is one video codec a browser plays.
type ClientProfileVideo struct {
	Codec       string   `json:"codec"`
	MaxBitDepth int      `json:"maxBitDepth"`
	Profiles    []string `json:"profiles,omitempty"`
}

// ClientProfileAudio is one audio codec a browser plays.
type ClientProfileAudio struct {
	Codec       string `json:"codec"`
	MaxChannels int    `json:"maxChannels"`
}

// ClientProfileSubtitles says which subtitles a browser draws.
type ClientProfileSubtitles struct {
	Text  bool `json:"text"`
	ASS   bool `json:"ass"`
	Image bool `json:"image"`
}
