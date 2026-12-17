package anilistapi_test

import (
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/testutil"
	"testing"
)

func newLiveAnilistClient(t testing.TB) anilist.AnilistClient {
	t.Helper()

	cfg := testutil.InitTestProvider(t, testutil.Anilist(), testutil.Live())
	if cfg.Provider.AnilistJwt == "" {
		t.Skip("anilist live tests require anilist_jwt")
	}

	return anilistapi.NewAnilistClient(anilistapi.NewTransport(), cfg.Provider.AnilistJwt, "")
}
