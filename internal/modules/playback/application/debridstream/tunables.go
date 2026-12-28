package debridstream

import (
	"os"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/util"
	"time"
)

// tunables are the waits, retries and system calls that tests shorten or fake. They were package
// variables until the playback module (refactor step S-15 (b)): a module keeps no package-level
// state, so each Repository has its own. The zero value means the defaults below, so a Repository
// built without NewRepository (tests) behaves as before.
type tunables struct {
	// downloadAttempts is how many times a local download is tried.
	downloadAttempts int
	// downloadRetryDelay is the pause before retry n.
	downloadRetryDelay func(n int) time.Duration
	// isMobile tells whether downloads run on a phone (temporary files in the app's folder).
	isMobile func() bool
	// addSettle is the pause after adding the release (domain.StartPolicy.AddSettle).
	addSettle time.Duration
	// languageStall is how long the download progress may stay unchanged before a language wait
	// gives up.
	languageStall time.Duration
	// pendingFilesPoll is how often the account's file list is read while waiting.
	pendingFilesPoll time.Duration
	// pendingFilesLimit is the ceiling of the wait for the file list of a release added without
	// it (a waited-for language release has its own, shorter limit; language_wait.go).
	pendingFilesLimit time.Duration
	// pendingFilesStall is how long that release's download may make no progress before the
	// wait gives up (domain.StartPolicy.FilesStall).
	pendingFilesStall time.Duration
	// pendingFilesSlowPhaseStall replaces it while the service fetches the metadata or processes
	// the finished download (domain.StartPolicy.FilesSlowPhaseStall).
	pendingFilesSlowPhaseStall time.Duration
	// pendingFilesNoDataLimit bounds a wait kept going only by weak signs
	// (domain.StartPolicy.FilesNoDataLimit).
	pendingFilesNoDataLimit time.Duration
	// rename moves a downloaded file or folder (os.Rename).
	rename func(oldpath, newpath string) error
	// subtitleStatus bounds the wait for the translation state of the external player link
	// (subtitleStatusTimeout).
	subtitleStatus time.Duration
	// nativeSubtitleStatus bounds the wait for the translation state sent to the browser's player
	// (nativeSubtitleStatusTimeout).
	nativeSubtitleStatus time.Duration
}

const defaultDownloadAttempts = 3

// startPolicy is the start's waits (domain.StartPolicy): the defaults, the language wait limit of
// LanguageWaitEnvVar, and the tunables tests set.
func (t tunables) startPolicy() domain.StartPolicy {
	p := domain.DefaultStartPolicy()
	p.LanguageWaitLimit = languageWaitLimit()
	if t.addSettle > 0 {
		p.AddSettle = t.addSettle
	}
	if t.languageStall > 0 {
		p.LanguageStall = t.languageStall
	}
	if t.pendingFilesPoll > 0 {
		p.FilesPoll = t.pendingFilesPoll
	}
	if t.pendingFilesLimit > 0 {
		p.FilesLimit = t.pendingFilesLimit
	}
	if t.pendingFilesStall > 0 {
		p.FilesStall = t.pendingFilesStall
	}
	if t.pendingFilesSlowPhaseStall > 0 {
		p.FilesSlowPhaseStall = t.pendingFilesSlowPhaseStall
	}
	if t.pendingFilesNoDataLimit > 0 {
		p.FilesNoDataLimit = t.pendingFilesNoDataLimit
	}
	return p
}

func (t tunables) attempts() int {
	if t.downloadAttempts > 0 {
		return t.downloadAttempts
	}
	return defaultDownloadAttempts
}

func (t tunables) retryDelay(n int) time.Duration {
	if t.downloadRetryDelay != nil {
		return t.downloadRetryDelay(n)
	}
	return time.Duration(n) * 2 * time.Second
}

func (t tunables) mobile() bool {
	if t.isMobile != nil {
		return t.isMobile()
	}
	return util.IsMobile()
}

func (t tunables) renamePath(oldpath, newpath string) error {
	if t.rename != nil {
		return t.rename(oldpath, newpath)
	}
	return os.Rename(oldpath, newpath)
}

func (t tunables) subtitleStatusTimeout() time.Duration {
	if t.subtitleStatus > 0 {
		return t.subtitleStatus
	}
	return subtitleStatusTimeout
}

func (t tunables) nativeSubtitleStatusTimeout() time.Duration {
	if t.nativeSubtitleStatus > 0 {
		return t.nativeSubtitleStatus
	}
	return nativeSubtitleStatusTimeout
}
