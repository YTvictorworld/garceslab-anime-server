// Package subtranslate is the contract of the subtitle translation module (Garceslab Anime):
// what the API, the TV and other modules (playback, through the host) may use. Spanish
// subtitles are translated on the server by a local language model when a file has none.
package subtranslate

import (
	"context"
	"time"
)

// WebSocket events, sent only to the devices that wait for a job (never broadcast).
const (
	// EventStatus carries a JobStatus (progress, ETA, done ranges, seq), at most every 2 s per job.
	EventStatus = "subtitle-translation"
	// EventChunk carries a Chunk: new translated lines; a device behind asks /lines?since=seq.
	EventChunk = "subtitle-translation-chunk"
)

// State is what the server says about the translation of a file.
type State string

// The states of /status and of the payload that comes with the stream link.
const (
	StateDisabled    State = "disabled"    // the service is off on the server
	StateOffline     State = "offline"     // the language model doesn't answer
	StateHasSpanish  State = "has-spanish" // the file has Spanish: nothing to do (no row)
	StateNoSource    State = "no-source"   // nothing to translate from
	StateNone        State = "none"        // no job yet (the profile has automatic translation off)
	StateQueued      State = "queued"      // waiting for the GPU
	StateExtracting  State = "extracting"  // reading the source lines from the file
	StateTranslating State = "translating" // in progress
	StateReady       State = "ready"       // 100 %
	StateFailed      State = "failed"      // see Error
	StateCancelled   State = "cancelled"   // cancelled from the web
	StateUnknown     State = "unknown"     // the file's tracks couldn't be read
)

// Track describes the generated track a client adds to its subtitle list.
type Track struct {
	Number int    `json:"number"` // 90001
	Title  string `json:"title"`  // "Español latino (traducción automática)"
	Lang   string `json:"lang"`   // "es-419"
	Codec  string `json:"codec"`  // the source's codec (S_TEXT/ASS or S_TEXT/UTF8)
	// Header is the ASS header of the output (styles of the file), empty for SRT.
	Header string `json:"header,omitempty"`
	// SourceLang is the canonical key of the source language ("en").
	SourceLang string `json:"sourceLang,omitempty"`
}

// JobStatus is a job's state for a client.
type JobStatus struct {
	State    State  `json:"state"`
	JobID    string `json:"jobId,omitempty"`
	Kind     string `json:"kind,omitempty"` // "translate" or "sync"
	Progress int    `json:"progress"`
	EtaSec   int    `json:"etaSec"`
	// DoneRanges are the translated stretches, in seconds ([[start, end], …]).
	DoneRanges [][2]float64 `json:"doneRanges,omitempty"`
	// AheadSec is how far ahead of the asking device the translation is.
	AheadSec int `json:"aheadSec,omitempty"`
	// Seq is the last chunk's sequence number (ask /lines?since=seq for newer lines).
	Seq   int64  `json:"seq"`
	Track *Track `json:"track,omitempty"`
	// FallbackLines stayed in the source language; Warning when they are over 10 %.
	FallbackLines int    `json:"fallbackLines,omitempty"`
	Warning       bool   `json:"warning,omitempty"`
	Error         string `json:"error,omitempty"`
	// AutoTranslate says whether the asking profile has automatic translation on.
	AutoTranslate bool `json:"autoTranslate"`
	// MaxWaitSec is how long the TV may wait for the first chunk before playing (5–10 s).
	MaxWaitSec int `json:"maxWaitSec,omitempty"`
	// Sync is the timing-corrected Spanish track of a file that has Spanish (Adenda 4), when
	// one was made or is being made.
	Sync *JobStatus `json:"sync,omitempty"`
	// GapFallback is the server's choice for untranslated parts: "source" or "none".
	GapFallback string `json:"gapFallback,omitempty"`
}

// Line is a subtitle line as the TV's streamed subtitle lines take it (times in seconds).
type Line struct {
	TrackNumber int      `json:"trackNumber"`
	ReadOrder   int      `json:"readOrder"`
	Start       float64  `json:"start"`
	End         float64  `json:"end"`
	Text        string   `json:"text"`
	Style       string   `json:"style,omitempty"`
	ASS         *LineASS `json:"ass,omitempty"`
	// Pending: the line is the source shown semi-transparent while its translation is not
	// ready (replaced by ReadOrder when it arrives).
	Pending bool `json:"pending,omitempty"`
}

// LineASS is the rest of an ASS packet.
type LineASS struct {
	Layer   string `json:"layer,omitempty"`
	Name    string `json:"name,omitempty"`
	MarginL string `json:"marginL,omitempty"`
	MarginR string `json:"marginR,omitempty"`
	MarginV string `json:"marginV,omitempty"`
	Effect  string `json:"effect,omitempty"`
}

// Lines is the answer of /jobs/:id/lines?since=seq.
type Lines struct {
	JobID string `json:"jobId"`
	Seq   int64  `json:"seq"`
	Lines []Line `json:"lines"`
	// Complete: every line of the track is in this answer or an earlier one.
	Complete bool `json:"complete"`
}

// Chunk is the EventChunk payload.
type Chunk struct {
	JobID      string       `json:"jobId"`
	Seq        int64        `json:"seq"`
	Lines      []Line       `json:"lines"`
	DoneRanges [][2]float64 `json:"doneRanges,omitempty"`
}

// Job is a row of the web's job list.
type Job struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	MediaID       int    `json:"mediaId"`
	Episode       int    `json:"episode"`
	SourceLang    string `json:"sourceLang"`
	SourceCodec   string `json:"sourceCodec"`
	Target        string `json:"target"`
	Preset        string `json:"preset"`
	Model         string `json:"model"`
	Status        string `json:"status"`
	Priority      int    `json:"priority"`
	Progress      int    `json:"progress"`
	LinesTotal    int    `json:"linesTotal"`
	LinesDone     int    `json:"linesDone"`
	LinesFallback int    `json:"linesFallback"`
	Warning       bool   `json:"warning"`
	Error         string `json:"error,omitempty"`
	Bytes         int64  `json:"bytes"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	FinishedAt    int64  `json:"finishedAt,omitempty"`
}

// AiringEntry is a row of the airing queue (Adenda 5).
type AiringEntry struct {
	ID          int64  `json:"id"`
	ProfileID   int64  `json:"profileId"`
	MediaID     int    `json:"mediaId"`
	Episode     int    `json:"episode"`
	AiringAt    int64  `json:"airingAt"`
	Status      string `json:"status"`
	Attempts    int    `json:"attempts"`
	NextCheckAt int64  `json:"nextCheckAt"`
	LastReason  string `json:"lastReason,omitempty"`
	JobID       string `json:"jobId,omitempty"`
}

// GlossaryEntry is a glossary row (MediaID 0: global).
type GlossaryEntry struct {
	MediaID int    `json:"mediaId"`
	Source  string `json:"source"`
	Target  string `json:"target"`
	Kind    string `json:"kind"`
	Origin  string `json:"origin"`
	Locked  bool   `json:"locked"`
	Review  bool   `json:"review"`
}

// Settings are the server's translation settings (Settings → Translation). The API key is
// never sent to the browser: only APIKeyConfigured. Every translation choice is the server's
// (a profile only switches automatic translation on or off).
//
// TODO(users): any profile can change them today, as the owner is the only one using the web;
// roles and permissions come with the users system and the separate admin dashboard (#101).
type Settings struct {
	Enabled          bool              `json:"enabled"`
	URL              string            `json:"url"`
	APIKeyConfigured bool              `json:"apiKeyConfigured"`
	Models           map[string]string `json:"models"` // preset → model name on the server
	DefaultPreset    string            `json:"defaultPreset"`
	DefaultTarget    string            `json:"defaultTarget"` // "es-419" or "es-ES"
	Honorifics       string            `json:"honorifics"`    // "keep" or "adapt"
	Signs            string            `json:"signs"`         // "none", "simple" or "all"
	MaxWaitSec       int               `json:"maxWaitSec"`    // 5–10
	// GapFallback is what the translated track shows where a line isn't translated yet:
	// "source" (the original line, italic and semi-transparent) or "none".
	GapFallback     string   `json:"gapFallback"`
	SourceLanguages []string `json:"sourceLanguages"`
	PrepareNext     bool     `json:"prepareNext"`
	AiringQueue     bool     `json:"airingQueue"`
	AutoSync        bool     `json:"autoSync"`
	RetentionDays   int      `json:"retentionDays"` // 0: never
	MaxSizeMB       int      `json:"maxSizeMb"`     // 0: no cap
	MaxLiveJobs     int      `json:"maxLiveJobs"`
	Slots           int      `json:"slots"`
	// ContextTokens is the model's context per request (llama-server -c ÷ -np; 8192 on a 4 GB
	// GPU): batches are split so prompt and answer fit.
	ContextTokens int `json:"contextTokens"`
	// The thermal guard (°C, medians of the last 3 readings 5 s apart): translation pauses when
	// the CPU reaches ThermalCPUPause or the GPU ThermalGPUPause, and resumes once the CPU is at
	// ThermalCPUResume or less and the GPU at ThermalGPUResume or less.
	ThermalCPUPause  int `json:"thermalCpuPause"`
	ThermalGPUPause  int `json:"thermalGpuPause"`
	ThermalCPUResume int `json:"thermalCpuResume"`
	ThermalGPUResume int `json:"thermalGpuResume"`
	// BatchPauseSec is a pause after each request to the model (0: none): it keeps the GPU
	// cooler and the fans quieter, at a cost in speed (4 s kept the GPU at 66–69 °C at ~56 %
	// of the throughput).
	BatchPauseSec int  `json:"batchPauseSec"`
	AllowScan     bool `json:"allowScan"`
	// NightFrom/NightTo limit the airing queue's jobs to a window (equal: no window).
	NightFrom int `json:"nightFrom"`
	NightTo   int `json:"nightTo"`
	// FromEnv lists the settings fixed by environment variables (read-only in the web).
	FromEnv []string `json:"fromEnv,omitempty"`
}

// SettingsPatch changes some settings (nil keeps). APIKey "" clears it.
type SettingsPatch struct {
	Enabled          *bool              `json:"enabled,omitempty"`
	URL              *string            `json:"url,omitempty"`
	APIKey           *string            `json:"apiKey,omitempty"`
	Models           *map[string]string `json:"models,omitempty"`
	DefaultPreset    *string            `json:"defaultPreset,omitempty"`
	DefaultTarget    *string            `json:"defaultTarget,omitempty"`
	Honorifics       *string            `json:"honorifics,omitempty"`
	Signs            *string            `json:"signs,omitempty"`
	MaxWaitSec       *int               `json:"maxWaitSec,omitempty"`
	GapFallback      *string            `json:"gapFallback,omitempty"`
	SourceLanguages  *[]string          `json:"sourceLanguages,omitempty"`
	PrepareNext      *bool              `json:"prepareNext,omitempty"`
	AiringQueue      *bool              `json:"airingQueue,omitempty"`
	AutoSync         *bool              `json:"autoSync,omitempty"`
	RetentionDays    *int               `json:"retentionDays,omitempty"`
	MaxSizeMB        *int               `json:"maxSizeMb,omitempty"`
	MaxLiveJobs      *int               `json:"maxLiveJobs,omitempty"`
	Slots            *int               `json:"slots,omitempty"`
	ContextTokens    *int               `json:"contextTokens,omitempty"`
	ThermalCPUPause  *int               `json:"thermalCpuPause,omitempty"`
	ThermalGPUPause  *int               `json:"thermalGpuPause,omitempty"`
	ThermalCPUResume *int               `json:"thermalCpuResume,omitempty"`
	ThermalGPUResume *int               `json:"thermalGpuResume,omitempty"`
	BatchPauseSec    *int               `json:"batchPauseSec,omitempty"`
	AllowScan        *bool              `json:"allowScan,omitempty"`
	NightFrom        *int               `json:"nightFrom,omitempty"`
	NightTo          *int               `json:"nightTo,omitempty"`
}

// ServiceInfo is the live state shown in Settings → Translation.
type ServiceInfo struct {
	Enabled    bool     `json:"enabled"`
	Online     bool     `json:"online"`
	Models     []string `json:"models"`
	LastError  string   `json:"lastError,omitempty"`
	CheckedAt  int64    `json:"checkedAt"`
	Running    int      `json:"running"`
	Queued     int      `json:"queued"`
	Finishing  int      `json:"finishing"`
	Prefetches int      `json:"prefetches"`
	Stored     int      `json:"stored"`
	// The thermal guard: paused, and the current medians (0: not known).
	ThermalPaused bool    `json:"thermalPaused"`
	CPUTempC      float64 `json:"cpuTempC,omitempty"`
	GPUTempC      float64 `json:"gpuTempC,omitempty"`
	StoredMB      float64 `json:"storedMb"`
}

// TestResult is the answer of "Test connection".
type TestResult struct {
	OK              bool     `json:"ok"`
	Models          []string `json:"models"`
	Sample          string   `json:"sample,omitempty"`
	Millis          int64    `json:"millis"`
	TokensPerSecond float64  `json:"tokensPerSecond"`
	Error           string   `json:"error,omitempty"`
}

// FileRequest identifies a file and who asks (playback, the API).
type FileRequest struct {
	ProfileID int64
	ClientID  string
	Provider  string
	InfoHash  string
	FileID    string
	FilePath  string
	MediaID   int
	Episode   int
	// Position is where the device starts (resume position), in seconds; -1 unknown.
	Position float64
}

// Service is what playback (through the host) asks of the module.
type Service interface {
	// StreamStatus is the translation state of a file for the stream link payload; it may
	// start a job (the profile has automatic translation on, no Spanish, a source track).
	StreamStatus(ctx context.Context, req FileRequest) JobStatus
	// Prefetch translates a file ahead (prepare the next episode), if it has no Spanish.
	Prefetch(ctx context.Context, req FileRequest) (JobStatus, error)
	// WaitTimeout is how long a client may wait for the first chunk.
	WaitTimeout() time.Duration
}
