package importer_test

import (
	"context"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	"seanime/internal/modules/library/infrastructure/localplatform"
	librarysqlite "seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	profilessqlite "seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/profiles/metadata"
	"seanime/internal/profiles/profilestest"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type env struct {
	svc  *profilessqlite.Service
	db   *gorm.DB
	meta *metadata.Service
	fake *profilestest.FakeAnilist
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open("", store.OtherTables{Library: librarysqlite.LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	svc, err := profilessqlite.New(st.Handle(), profilessqlite.Options{Avatars: avatars.MustLoad()})
	require.NoError(t, err)
	fake := profilestest.NewFakeAnilist(t)
	meta, err := metadata.New(metadata.Options{Client: fake, Snapshots: catalogsqlite.NewSnapshots(st.DB())})
	require.NoError(t, err)
	return &env{svc: svc, db: st.DB(), meta: meta, fake: fake}
}

func (e *env) profile(t *testing.T, name string) (*profiles.Profile, *localplatform.Platform, context.Context) {
	t.Helper()
	p, err := e.svc.Create(context.Background(), profiles.CreateInput{Name: name, AvatarID: avatars.MustLoad().All()[0].ID})
	require.NoError(t, err)
	return p, localplatform.New(localplatform.Options{ProfileID: p.ID, DB: e.db, Meta: e.meta}), profiles.WithProfile(context.Background(), p)
}

type authenticated struct{ *profilestest.FakeAnilist }

func (authenticated) IsAuthenticated() bool { return true }

func favIDs(favs []*localplatform.ProfileFavourite) []int {
	ret := make([]int, 0, len(favs))
	for _, f := range favs {
		ret = append(ret, f.RefID)
	}
	return ret
}
