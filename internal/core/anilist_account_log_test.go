package core

import (
	"bytes"
	"testing"

	"seanime/internal/database/models"
	"seanime/internal/user"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Regression test for #179: the server logged "Authenticated to AniList" also when no AniList
// account was connected and the user was the simulated one (no token).
func TestLogAnilistAccount(t *testing.T) {
	real, err := user.NewUser(&models.Account{Username: "someone", Token: "token", Viewer: []byte(`{"name":"someone"}`)})
	require.NoError(t, err)

	for _, tt := range []struct {
		name    string
		user    *user.User
		want    string
		notWant string
	}{
		{name: "real account", user: real, want: "app: Authenticated to AniList", notWant: "simulated"},
		{name: "simulated user", user: user.NewSimulatedUser(), want: "app: No AniList account, running with a simulated user", notWant: "Authenticated"},
		{name: "no user", user: nil, want: "app: No AniList account, running with a simulated user", notWant: "Authenticated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := zerolog.New(&buf)
			logAnilistAccount(&logger, tt.user)
			require.Contains(t, buf.String(), tt.want)
			require.NotContains(t, buf.String(), tt.notWant)
		})
	}
}
