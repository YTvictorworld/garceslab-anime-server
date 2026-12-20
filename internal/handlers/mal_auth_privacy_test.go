package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not real tokens.
const (
	fakeMalAccessToken  = "fake-mal-access-token-288"
	fakeMalRefreshToken = "fake-mal-refresh-token-288"
)

type fakeMalTokenTransport struct{ calls int }

func (f *fakeMalTokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls++
	if req.URL.Host != "myanimelist.net" {
		return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}
	body := `{"access_token":"` + fakeMalAccessToken + `","refresh_token":"` + fakeMalRefreshToken + `","expires_in":3600,"token_type":"Bearer"}`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// #288: signing in to MyAnimeList saves the tokens on the server; the client only learns that it
// worked. (The web's callback page never used the tokens.)
func TestMALAuthKeepsTheTokensOnTheServer(t *testing.T) {
	env := newProfilesTestEnv(t)
	fake := &fakeMalTokenTransport{}
	prev := http.DefaultTransport
	http.DefaultTransport = fake
	t.Cleanup(func() { http.DefaultTransport = prev })

	code, body := env.rawCall("POST", "/api/v1/mal/auth", "web", "", map[string]any{"code": "c", "state": "s", "code_verifier": "v"})
	http.DefaultTransport = prev
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, 1, fake.calls, "the token request was not made")
	assert.NotContains(t, body, fakeMalAccessToken, "the answer holds the access token")
	assert.NotContains(t, body, fakeMalRefreshToken, "the answer holds the refresh token")
	assert.Contains(t, body, `"authenticated":true`)

	info, err := env.app.Database.GetMalInfo()
	require.NoError(t, err)
	assert.Equal(t, fakeMalAccessToken, info.AccessToken, "the server did not keep the access token")
	assert.Equal(t, fakeMalRefreshToken, info.RefreshToken, "the server did not keep the refresh token")
}
