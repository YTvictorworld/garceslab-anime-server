package application

import (
	"context"
	"errors"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// Job kinds.
const (
	KindTranslate = "translate"
	KindSync      = "sync"
)

// Job is a translation (or timing correction) of one source track of one file.
type Job struct {
	ID            string
	Kind          string
	ResultKey     string
	File          domain.FileRef
	MediaID       int
	Episode       int
	SourceTrack   int
	SourceUID     uint64
	SourceLang    string
	SourceCodec   string
	Target        string
	Preset        string
	Model         string
	PromptVersion int
	Status        domain.JobStatus
	LinesTotal    int
	LinesDone     int
	LinesFallback int
	Error         string
	Attempts      int
	// Watched: some device asked while playing (the job is finished even if it leaves).
	Watched bool
	// Seq is the job's last line sequence number (devices ask /lines?since=seq).
	Seq          int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
	FinishedAt   time.Time
	LastAccessAt time.Time
}

// JobRequest is someone waiting for a job: a device (client id) of a profile, why, and where
// it is in the episode.
type JobRequest struct {
	JobID     string
	ProfileID int64
	ClientID  string
	Reason    domain.Reason
	Position  time.Duration
	Paused    bool
	// Watching: the device is playing the file now (cleared when it leaves).
	Watching  bool
	UpdatedAt time.Time
}

// JobFilter filters the job list.
type JobFilter struct {
	Statuses []domain.JobStatus
	MediaID  int
	Limit    int
}

// AiringEntry is a row of the airing queue.
type AiringEntry struct {
	ID          int64
	ProfileID   int64
	MediaID     int
	Episode     int
	AiringAt    time.Time
	Status      domain.AiringStatus
	Attempts    int
	NextCheckAt time.Time
	LastReason  string
	JobID       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// StoredSettings are the server settings as saved (with the API key).
type StoredSettings struct {
	subtranslate.Settings
	APIKey string
}

// ErrNotFound is a missing job or entry.
var ErrNotFound = errors.New("not found")

// Store is subtranslate.db.
type Store interface {
	// CreateJob inserts a job unless one with the same result key exists; it returns the
	// existing one then (created false).
	CreateJob(ctx context.Context, j Job) (Job, bool, error)
	GetJob(ctx context.Context, id string) (Job, error)
	ListJobs(ctx context.Context, f JobFilter) ([]Job, error)
	JobsForFile(ctx context.Context, fileKey string) ([]Job, error)
	UpdateJob(ctx context.Context, j Job) error
	DeleteJob(ctx context.Context, id string) error
	// TouchJob records that a job's lines were read (retention counts from it).
	TouchJob(ctx context.Context, id string, at time.Time) error

	PutRequest(ctx context.Context, r JobRequest) error
	Requests(ctx context.Context, jobID string) ([]JobRequest, error)
	// StopWatching marks every request of a device as not watching (it left the player).
	StopWatching(ctx context.Context, clientID string) error

	Glossary(ctx context.Context, mediaID int) ([]domain.GlossaryEntry, error)
	SaveGlossary(ctx context.Context, mediaID int, entries []domain.GlossaryEntry) error

	// MemoryLookup returns the translation memory's translations of normalized source lines.
	MemoryLookup(ctx context.Context, mediaID int, target string, sources []string) (map[string]string, error)
	MemoryPut(ctx context.Context, mediaID int, target, model string, pairs map[string]string) error

	PutAiring(ctx context.Context, e AiringEntry) (AiringEntry, error)
	AiringDue(ctx context.Context, now time.Time) ([]AiringEntry, error)
	ListAiring(ctx context.Context, profileID int64) ([]AiringEntry, error)
	GetAiring(ctx context.Context, id int64) (AiringEntry, error)
	FindAiring(ctx context.Context, profileID int64, mediaID, episode int) (AiringEntry, error)

	LoadSettings(ctx context.Context) (StoredSettings, bool, error)
	SaveSettings(ctx context.Context, s StoredSettings) error
}

// SourceData is a job's extracted source track: the header and every line (kept so the job
// finishes without the device or the debrid service).
type SourceData struct {
	Codec    string
	Header   string
	Lines    []domain.Line
	Duration time.Duration
	Complete bool
	Chapters []Chapter
}

// Chapter is a chapter of the file (to start W0 after the opening).
type Chapter struct {
	Start time.Duration
	End   time.Duration
	Title string
}

// PartLine is a translated line of a job, in the order they were made (Seq grows).
type PartLine struct {
	Seq       int64
	ReadOrder int
	Text      string
	Fallback  bool
}

// Files keeps a job's files in the data folder (paths from the job id only: no names).
type Files interface {
	SaveSource(jobID string, src SourceData) error
	LoadSource(jobID string) (SourceData, bool, error)
	AppendParts(jobID string, parts []PartLine) error
	LoadParts(jobID string) ([]PartLine, error)
	SaveResult(jobID string, ext string, data []byte) error
	Result(jobID string) (data []byte, ext string, ok bool, err error)
	Size(jobID string) int64
	Delete(jobID string) error
}

// FileTracks is a file's subtitle tracks and header, read from the file.
type FileTracks struct {
	Tracks   []domain.Track
	Headers  map[int]string // track number → CodecPrivate (ASS header)
	Chapters []Chapter
	Duration time.Duration
}

// Extractor reads a file's tracks and a track's lines from the debrid link (paced Range reads).
type Extractor interface {
	Tracks(ctx context.Context, file domain.FileRef) (FileTracks, error)
	// Lines emits the lines of a track, the part around focus first (focus < 0: from the
	// start). It returns when every line was emitted.
	Lines(ctx context.Context, file domain.FileRef, track int, focus time.Duration, emit func([]domain.Line) error) error
}

// ErrUnreadable means the file's subtitles can't be read (not Matroska, an unknown encoding, a
// server that doesn't answer range requests…): retrying won't help.
var ErrUnreadable = errors.New("the file's subtitles can't be read")

// ErrSourceNotReady means the source track isn't there yet: an OCR track not recognised (or
// recognised empty, from before the test-server fix of #100, and being run again). Not a
// transient error to retry: the job ends, and the track's "ready" event starts a new one once it
// has lines.
var ErrSourceNotReady = errors.New("the subtitles aren't recognised yet")

// ErrSourceFormat means part of a track can't be parsed (a malformed element at some place of
// the file): after a few readings in a row that end there without progress, the episode is
// finished with the lines read.
var ErrSourceFormat = errors.New("part of the subtitles can't be parsed")

// ErrNoSubtitleIndex means the file has no index of its subtitle blocks and reading it whole
// is not allowed now.
var ErrNoSubtitleIndex = errors.New("the file has no subtitle index")

// QuickTracks answers "which subtitle tracks does this file have?" from the release's track
// probe cache when it can (ok false: unknown, read the file).
type QuickTracks interface {
	CachedTracks(ctx context.Context, file domain.FileRef) ([]domain.Track, bool)
}

// ProfilePrefs are a profile's translation choices (player prefs) with the server defaults
// applied.
type ProfilePrefs struct {
	AutoTranslate bool
	Target        string
	Preset        string
	GapFallback   string // "source" or "none"
	AutoSync      bool
	// IgnoredLabels and SubtitleLanguages come from the profile's subtitle preferences.
	IgnoredLabels     []string
	SubtitleLanguages []string
	AutoSkipOpening   bool
}

// Prefs reads a profile's player preferences (nil fields: the defaults).
type Prefs interface {
	Prefs(ctx context.Context, profileID int64) (PrefsValues, error)
}

// PrefsValues are the raw values from the profile (nil: not set). Automatic translation on/off
// is the profile's only translation choice; the rest are server settings.
type PrefsValues struct {
	AutoTranslate     *bool
	IgnoredLabels     string
	SubtitleLanguages string
	AutoSkipOpening   *bool
}

// Catalog is what the module asks of the catalog: titles and characters (glossary seeds) and
// the next airing episode (airing queue).
type Catalog interface {
	Series(ctx context.Context, mediaID int) (SeriesInfo, error)
}

// SeriesInfo is a series' data for prompts, seeds and the airing queue.
type SeriesInfo struct {
	Title          string
	Titles         []string
	Synopsis       string
	CharacterNames []string
	Releasing      bool
	// NextEpisode and NextAiringAt: the next episode to air (0: none known).
	NextEpisode  int
	NextAiringAt time.Time
	// AiredEpisodes is the last aired episode number.
	AiredEpisodes int
}

// Resume is where a profile left an episode (0: from the start).
type Resume interface {
	ResumePosition(ctx context.Context, profileID int64, mediaID, episode int) time.Duration
}

// OpeningFinder says where the opening ends (skip data), 0 when unknown.
type OpeningFinder interface {
	OpeningEnd(ctx context.Context, mediaID, episode int, chapters []Chapter) time.Duration
}

// ReleasePick is the result of a release choice for an episode ahead of time.
type ReleasePick struct {
	Found  bool
	Cached bool
	File   domain.FileRef
	Reason string
}

// ReleaseFinder runs the auto-select of an episode for a profile without starting a stream
// (the airing queue).
type ReleaseFinder interface {
	Pick(ctx context.Context, profileID int64, mediaID, episode int) (ReleasePick, error)
}

// Thermometer reads the machine's temperatures in °C (an error: that sensor can't be read).
type Thermometer interface {
	CPU() (float64, error)
	GPU() (float64, error)
}

// Events sends websocket events to devices.
type Events interface {
	SendTo(clientID string, event string, payload any)
}

// Clock is the time source (a fake in tests).
type Clock interface {
	Now() time.Time
	// After returns a channel that fires after d.
	After(d time.Duration) <-chan time.Time
}
