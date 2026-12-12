package anonymize

import (
	"seanime/internal/database/models"
	"testing"
)

// Locks what the log viewer hides (the code moved here from internal/report unchanged, S-16a).
func TestAnonymize(t *testing.T) {
	in := "user alice opened /home/alice/anime and C:\\Users\\alice\\x\n" +
		"GET https://example.test/a?token=abc123&x=1 password=hunter2\n" +
		"debrid key KEY-123 vlc pass vlcpass; seanime stays\n"
	got := Anonymize(Options{
		Content:        []byte(in),
		Settings:       &models.Settings{MediaPlayer: &models.MediaPlayerSettings{VlcPassword: "vlcpass"}},
		DebridSettings: &models.DebridSettings{ApiKey: "KEY-123"},
		Username:       "alice",
	})
	want := "user [REDACTED] opened /home/[REDACTED]/anime and C:\\Users\\[REDACTED]\\x\n" +
		"GET https://example.test/a?token=[REDACTED]&x=1 password=[REDACTED]\n" +
		"debrid key [REDACTED] vlc pass [REDACTED]; seanime stays\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}

	// Nothing to hide: the content comes back as it was; empty values are never "hidden".
	if got := Anonymize(Options{Content: []byte("plain"), Settings: &models.Settings{}}); got != "plain" {
		t.Fatalf("got %q", got)
	}
}
