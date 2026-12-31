package host

import (
	"context"
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/events"
	"seanime/internal/modules/profiles"
	"seanime/internal/modules/profiles/infrastructure/store"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// openProfiles opens profiles.db in the data dir with the same options as before refactor step
// S-12 (the pragmas are read back from the connection), applies the schema and builds the
// profiles module; the module is mounted last, with its ports, when core.App has it.
func TestOpenProfilesOpensProfilesDBAndBuildsTheModule(t *testing.T) {
	logger := zerolog.Nop()
	dir := t.TempDir()
	parts, err := openProfiles(dir, nil, events.NewMockWSEventManager(&logger), &logger)
	require.NoError(t, err)
	t.Cleanup(func() { _ = parts.Close() })

	require.FileExists(t, filepath.Join(dir, store.FileName))
	require.Equal(t, filepath.Join(dir, store.FileName), parts.DB.Path())
	var fk, busy, sync int
	var mode string
	db := parts.DB.Gorm()
	require.NoError(t, db.Raw("PRAGMA foreign_keys").Scan(&fk).Error)
	require.NoError(t, db.Raw("PRAGMA busy_timeout").Scan(&busy).Error)
	require.NoError(t, db.Raw("PRAGMA synchronous").Scan(&sync).Error)
	require.NoError(t, db.Raw("PRAGMA journal_mode").Scan(&mode).Error)
	require.Equal(t, 1, fk)
	require.Equal(t, 30000, busy)
	require.Equal(t, 1, sync) // NORMAL
	require.Equal(t, "wal", mode)
	var version int
	require.NoError(t, db.Raw("SELECT MAX(version) FROM profiles_schema_version").Scan(&version).Error)
	require.Equal(t, store.LatestVersion(), version)

	require.NotNil(t, parts.Service)
	require.NotNil(t, parts.Lane)
	require.NotNil(t, parts.Tags)
	require.NotNil(t, parts.Viewers)
	require.NotNil(t, parts.Settings)
	require.NotNil(t, parts.LaneWS)
	require.NotNil(t, parts.ProfileWS(1))
	st := parts.Service.Status(context.Background())
	require.True(t, st.Enabled)
	require.True(t, st.NeedsSetup)

	app := &core.App{ProfilesParts: parts}
	m := profilesModuleOf(app)
	require.NotNil(t, m)
	require.Nil(t, profilesModuleOf(&core.App{}))
	mods := activeModules(Deps{Logger: logger, DataDir: t.TempDir(), IsOffline: func() bool { return false },
		ActivePlatform: noPlatform, Profiles: m})
	require.Equal(t, "profiles", mods[len(mods)-1].Name())
	require.NoError(t, m.Start(context.Background()))
	require.NoError(t, m.Stop(context.Background()))
}

// A data dir that can't hold profiles.db stops the startup (core.NewApp exits on the error).
func TestOpenProfilesFailsWithoutItsFolder(t *testing.T) {
	logger := zerolog.Nop()
	file := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := openProfiles(filepath.Join(file, "data"), nil, events.NewMockWSEventManager(&logger), &logger)
	require.Error(t, err)
}

// The profiles module's configuration comes from the environment, read here (ConfigFrom).
func TestProfilesConfigFromTheEnvironment(t *testing.T) {
	env := map[string]string{
		"SEANIME_PROFILES_ENFORCE":        " true ",
		"SEANIME_MAX_VIEWERS":             "2",
		"SEANIME_VIEWER_IDLE_TIMEOUT":     "10m",
		"SEANIME_VIEWER_DISCONNECT_GRACE": "30s",
	}
	cfg := profiles.ConfigFrom(func(k string) string { return env[k] })
	require.Equal(t, profiles.Config{Enforce: true, MaxViewers: 2, ViewerIdleTimeout: 10 * time.Minute, ViewerDisconnectGrace: 30 * time.Second}, cfg)
	require.Equal(t, profiles.Config{}, profiles.ConfigFrom(func(string) string { return "" }))
	require.False(t, profiles.ConfigFrom(func(k string) string {
		if strings.HasSuffix(k, "ENFORCE") {
			return "nope"
		}
		return ""
	}).Enforce)
}
