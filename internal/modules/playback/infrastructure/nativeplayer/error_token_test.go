package nativeplayer

import (
	"errors"
	"seanime/internal/events"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// #278: the error shown on the player (the TV) never carries a download link's token, whoever
// built the error.
func TestPlayerErrorNeverShowsALinkToken(t *testing.T) {
	const fakeToken = "FAKELINKTOKEN278"
	var out strings.Builder
	logger := zerolog.Nop()
	ws := &recordingWS{MockWSEventManager: events.NewMockWSEventManager(&logger), out: &out}
	np := New(NewNativePlayerOptions{WsEventManager: ws, Logger: &logger, VideoCore: &recordingVideoCore{out: &out}})

	np.Error("tv", errors.New(`failed to load playback info: Get "https://dl.example/d/file.mkv?token=`+fakeToken+`": EOF`))

	if !strings.Contains(out.String(), "failed to load playback info") {
		t.Fatalf("the player should hear the plain reason, got %q", out.String())
	}
	if strings.Contains(out.String(), fakeToken) {
		t.Fatalf("the error sent to the player shows the token: %q", out.String())
	}
}
