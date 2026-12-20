package plugin

// Characterization of the plugin API's fixed tables (refactor step S-18b, part (b), which turns
// them from package variables into functions): the cron macros and the top level of the settings
// a plugin sees. Rewrite the golden file only on purpose:
//
//	go test ./internal/modules/extensions/application/plugin -run Characterization -update-golden

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func sortedInts(m map[int]struct{}) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func TestCharacterizationPluginTables(t *testing.T) {
	var b strings.Builder
	b.WriteString("== cron expressions\n")
	for _, expr := range []string{"@yearly", "@annually", "@monthly", "@weekly", "@daily", "@midnight", "@hourly",
		"@30min", "@15min", "@10min", "@5min", "@1min", "@every", "@DAILY", "daily", "*/7 * * * *"} {
		s, err := NewSchedule(expr)
		if err != nil {
			fmt.Fprintf(&b, "%s: error %s\n", expr, err)
			continue
		}
		fmt.Fprintf(&b, "%s: minutes=%v hours=%v days=%v months=%v daysOfWeek=%v raw=%q\n", expr,
			sortedInts(s.Minutes), sortedInts(s.Hours), sortedInts(s.Days), sortedInts(s.Months), sortedInts(s.DaysOfWeek), s.rawExpr)
	}

	b.WriteString("== settings roots\n")
	roots := appSettingsRootFields()
	names := make([]string, 0, len(roots))
	for name := range roots {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "%s: %s\n", name, roots[name])
	}

	got := []byte(b.String())
	path := filepath.Join("testdata", "plugin_tables.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), string(got))
}
