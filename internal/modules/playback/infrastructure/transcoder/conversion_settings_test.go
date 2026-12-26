package mediastream

import (
	"sync/atomic"
	"testing"

	"seanime/internal/database/models"
	"seanime/internal/modules/playback/infrastructure/budget"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
	"seanime/internal/testutil"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// A saved conversion setting applies without a restart: the budget reads the settings the
// module was last loaded with for every new conversion, and the video converter's self-check
// runs again after each (re)load.
func TestConversionSettingsApplyWithoutRestart(t *testing.T) {
	repo := &Repository{
		logger:     testutil.NewTestEnv(t).Logger(),
		settings:   mo.None[*models.MediastreamSettings](),
		transcoder: mo.None[*cassette.Cassette](),
	}
	var checks atomic.Int32
	repo.SetOnSettingsChanged(func() { checks.Add(1) })
	require.Nil(t, repo.CurrentSettings())
	require.Equal(t, budget.DefaultMaxConversions, budget.LimitsFrom(repo.CurrentSettings()).MaxConversions)

	four := 4
	repo.InitializeModules(&models.MediastreamSettings{MaxSimultaneousConversions: &four}, t.TempDir(), t.TempDir())
	require.Equal(t, 4, budget.LimitsFrom(repo.CurrentSettings()).MaxConversions)
	require.EqualValues(t, 1, checks.Load())

	zero := 0
	repo.InitializeModules(&models.MediastreamSettings{MaxSimultaneousConversions: &zero}, t.TempDir(), t.TempDir())
	require.Equal(t, 0, budget.LimitsFrom(repo.CurrentSettings()).MaxConversions, "0 turns conversion off")
	require.EqualValues(t, 2, checks.Load())
}
