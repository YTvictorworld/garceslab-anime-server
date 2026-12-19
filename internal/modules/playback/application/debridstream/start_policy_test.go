package debridstream

import (
	"seanime/internal/modules/playback/domain"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The start's waits come from the domain's policy: the zero tunables give today's defaults, the
// environment sets the language wait limit and tests shorten the rest.
func TestStartPolicyFromTunables(t *testing.T) {
	t.Setenv(LanguageWaitEnvVar, "")
	assert.Equal(t, domain.DefaultStartPolicy(), tunables{}.startPolicy())

	t.Setenv(LanguageWaitEnvVar, "90s")
	p := tunables{languageStall: 50 * time.Millisecond, pendingFilesPoll: 5 * time.Millisecond, pendingFilesLimit: time.Second, pendingFilesStall: 70 * time.Millisecond}.startPolicy()
	want := domain.DefaultStartPolicy()
	want.LanguageWaitLimit = 90 * time.Second
	want.LanguageStall = 50 * time.Millisecond
	want.FilesPoll = 5 * time.Millisecond
	want.FilesLimit = time.Second
	want.FilesStall = 70 * time.Millisecond
	assert.Equal(t, want, p)

	t.Setenv(LanguageWaitEnvVar, "2h")
	assert.Equal(t, domain.MaxLanguageWait, tunables{}.startPolicy().LanguageWaitLimit)
}
