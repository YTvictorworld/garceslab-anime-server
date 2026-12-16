package anilistapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTransportIsSharedByItsClients: a new transport is on the official API; every client
// built on it follows its provider, and another transport is not affected.
func TestTransportIsSharedByItsClients(t *testing.T) {
	tr := NewTransport()
	assert.Equal(t, OfficialRequestProviderName, tr.CurrentRequestProviderName())
	a := NewAnilistClient(tr, "", "")
	b := NewAnilistClient(tr, "", "")
	assert.False(t, a.IsAuthenticated())

	require.NoError(t, tr.UseCustomAPI(CustomClientConfig{Name: "x", Endpoint: "http://127.0.0.1:1/graphql", Authenticated: true}))
	assert.True(t, a.IsAuthenticated())
	assert.True(t, b.IsAuthenticated())

	other := NewTransport()
	assert.Equal(t, OfficialRequestProviderName, other.CurrentRequestProviderName())
	assert.False(t, NewAnilistClient(other, "", "").IsAuthenticated())
}
