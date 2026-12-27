package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// FileRef identifies a file of a release in a debrid service. A file of a torrent never
// changes, so this is enough to identify its subtitles (no content hash).
type FileRef struct {
	Provider string
	InfoHash string
	FileID   string
	FilePath string
}

// Key is the file key: sha256(lower(provider) | lower(infoHash) | fileID) in hex, the file path
// added only when there is no file id. Paths on disk and logs use it: no release or file name ever
// appears in them. The path used to be part of it always, and an auto-selected start sends it
// while a hand-picked one doesn't: the same file got two keys and two translations.
func (f FileRef) Key() string {
	if f.FileID == "" {
		return LegacyFileKey(f.Provider, f.InfoHash, f.FileID, f.FilePath)
	}
	h := sha256.Sum256([]byte(strings.ToLower(f.Provider) + "|" + strings.ToLower(f.InfoHash) + "|" + f.FileID))
	return hex.EncodeToString(h[:])
}

// LegacyFileKey is the key before: the path always in it.
func LegacyFileKey(provider, infoHash, fileID, filePath string) string {
	h := sha256.Sum256([]byte(strings.ToLower(provider) + "|" + strings.ToLower(infoHash) + "|" + fileID + "|" + filePath))
	return hex.EncodeToString(h[:])
}

// ResultKey identifies a translation: file + source track + target variant + preset + prompt
// version. Two profiles that ask for the same thing share the job and the result; another
// variant (es-ES) is another job.
func ResultKey(fileKey string, sourceTrackUID uint64, sourceTrack int, target, preset string, promptVersion int) string {
	src := strconv.FormatUint(sourceTrackUID, 10)
	if sourceTrackUID == 0 {
		src = "n" + strconv.Itoa(sourceTrack)
	}
	h := sha256.Sum256([]byte(fileKey + "|" + src + "|" + strings.ToLower(target) + "|" + preset + "|" + strconv.Itoa(promptVersion)))
	return hex.EncodeToString(h[:])
}

// JobStatus is where a translation job is.
type JobStatus string

// The job statuses. A started job always finishes (Adenda 2): leaving the player, closing the
// app or a restart only lowers its priority; only a manual cancel from the web stops it.
const (
	JobQueued      JobStatus = "queued"
	JobExtracting  JobStatus = "extracting"
	JobTranslating JobStatus = "translating"
	JobDone        JobStatus = "done"
	JobFailed      JobStatus = "failed"
	JobCancelled   JobStatus = "cancelled"
)

// Active reports whether the job still has work to do.
func (s JobStatus) Active() bool {
	return s == JobQueued || s == JobExtracting || s == JobTranslating
}

// Reason is why someone asked for a job.
type Reason string

// The reasons.
const (
	ReasonPlaying  Reason = "playing"  // a device is playing the file now
	ReasonManual   Reason = "manual"   // the "Translate now" button
	ReasonPrefetch Reason = "prefetch" // prepare the next episode, or the airing queue
)

// Priority is the queue class of a job, lower first (Adenda 2, A2.1): watching now; finishing
// a started job; the manual button; preparing ahead.
type Priority int

// The priorities.
const (
	PriorityWatching Priority = 0
	PriorityFinish   Priority = 1
	PriorityManual   Priority = 2
	PriorityPrefetch Priority = 3
)

// JobPriority is a job's class from who is waiting for it now: a device watching wins; a job
// that has started (some lines done) and nobody watches is "finish"; otherwise the best reason
// among its requests.
func JobPriority(watching bool, started bool, reasons []Reason) Priority {
	if watching {
		return PriorityWatching
	}
	if started {
		return PriorityFinish
	}
	p := PriorityPrefetch
	for _, r := range reasons {
		switch r {
		case ReasonPlaying:
			// The device stopped watching but asked while playing: the job was meant to
			// be finished.
			if PriorityFinish < p {
				p = PriorityFinish
			}
		case ReasonManual:
			if PriorityManual < p {
				p = PriorityManual
			}
		}
	}
	return p
}

// Rank orders the jobs for the GPU (A3.11): the urgent, ahead, cushion and gap needs of the
// jobs someone watches, then started jobs to finish, then manual, then preparing ahead.
// Within a rank, the job whose viewer has least ahead first, then the oldest.
func Rank(p Priority, need Need) int {
	if p == PriorityWatching {
		if need >= NeedRest {
			return int(NeedGaps)
		}
		return int(need)
	}
	return int(NeedGaps) + int(p)
}

// Progress is the share of translatable lines done (0–100). A job without translatable lines
// is complete.
func Progress(done, total int) int {
	if total <= 0 {
		return 100
	}
	if done >= total {
		return 100
	}
	return done * 100 / total
}

// ETA estimates the time left from the measured speed (lines per second), 0 when unknown.
func ETA(done, total int, linesPerSecond float64) time.Duration {
	if linesPerSecond <= 0 || done >= total {
		return 0
	}
	return time.Duration(float64(total-done) / linesPerSecond * float64(time.Second))
}

// FallbackWarning reports whether too many lines stayed in the source language (more than
// 10 %): the job ends as done with a warning, and the web offers a retry.
func FallbackWarning(fallback, total int) bool {
	return total > 0 && fallback*10 > total
}

// TrackNumber is the number of the generated track the clients add (outside Matroska's range
// of real tracks in practice).
const TrackNumber = 90001

// TrackTitle is the generated track's label (plan §7.6), with the progress while it is not
// complete ("Español latino (traducción automática) · 30 %" is built by the clients).
func TrackTitle(target string) string {
	if strings.EqualFold(target, "es-ES") {
		return "Español de España (traducción automática)"
	}
	return "Español latino (traducción automática)"
}

// SyncedTrackTitle is the label of a Spanish track whose timing was corrected (Adenda 4).
func SyncedTrackTitle() string { return "Español (sincronizado)" }
