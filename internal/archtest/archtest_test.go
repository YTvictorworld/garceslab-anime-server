package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitecture checks the whole repository against the rules. Code that already broke a rule
// when the test was added is in legacy_allowlist.txt; everything else must follow them.
func TestArchitecture(t *testing.T) {
	root := repoRoot(t)
	pkgs, err := loadRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) < 100 {
		t.Fatalf("read only %d packages under %s; the loader is skipping code", len(pkgs), root)
	}
	owners := readTableOwners(t)
	allow := readAllowlist(t)

	violations := check(pkgs, owners)
	unexpected, stale := applyAllowlist(violations, allow)
	for _, v := range unexpected {
		t.Errorf("%s\n    (see docs/architecture/archtest.md; don't add it to legacy_allowlist.txt: the list only shrinks)", v)
	}
	for _, s := range stale {
		t.Errorf("legacy_allowlist.txt: %s no longer breaks its rule: delete the line (the list only shrinks)", s)
	}
	t.Logf("%d packages, %d inherited exceptions in use", len(pkgs), len(allow)-len(stale))
}

func TestAllowlistFile(t *testing.T) {
	readAllowlist(t)
}

func TestTableOwnersFile(t *testing.T) {
	owners := readTableOwners(t)
	if len(owners) == 0 {
		t.Fatal("table_owners.txt is empty")
	}
}

// TestTableOwnersFollowParkingDecision locks the maintainer's decision (refactor step S-03,
// docs/architecture/overview.md "What is parked and what isn't") in the real table_owners.txt:
// features that are not parked never own a table as parked/<feature>, and mediastream's settings
// belong to playback, which will hold the transcoder (#100).
func TestTableOwnersFollowParkingDecision(t *testing.T) {
	owners := readTableOwners(t)
	notParked := []string{"mediastream", "directstream", "nativeplayer", "videocore", "mkvparser", "matroska", "continuity", "customsource"}
	for table, own := range owners {
		for _, o := range own {
			for _, f := range notParked {
				if o == "parked/"+f {
					t.Errorf("table %s is owned by %s, but %s is not parked", table, o, f)
				}
			}
		}
	}
	if got := strings.Join(owners["mediastream_settings"], ","); got != "playback" {
		t.Errorf("mediastream_settings: owner %q, want playback", got)
	}

	// The SQL rule with the real map: playback may name its own mediastream_settings, but not
	// the table of a parked feature.
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module seanime\n\ngo 1.27.1\n",
		"internal/modules/playback/infrastructure/sqlite/q.go": "package sqlite\n\n" +
			"const own = \"SELECT * FROM mediastream_settings\"\n" +
			"const parked = \"SELECT * FROM torrentstream_settings\"\n",
	}
	for path, src := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := loadRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range check(pkgs, owners) {
		got = append(got, v.key())
	}
	want := "sql-tables internal/modules/playback/infrastructure/sqlite/q.go torrentstream_settings"
	if strings.Join(got, "\n") != want {
		t.Errorf("violations:\n  got  %q\n  want [%q]", got, want)
	}
}

func readAllowlist(t *testing.T) map[string]int {
	t.Helper()
	data, err := os.ReadFile("legacy_allowlist.txt")
	if err != nil {
		t.Fatal(err)
	}
	allow, errs := parseAllowlist(string(data))
	for _, err := range errs {
		t.Errorf("legacy_allowlist.txt: %v", err)
	}
	return allow
}

func readTableOwners(t *testing.T) map[string][]string {
	t.Helper()
	data, err := os.ReadFile("table_owners.txt")
	if err != nil {
		t.Fatal(err)
	}
	owners, errs := parseTableOwners(string(data))
	for _, err := range errs {
		t.Errorf("table_owners.txt: %v", err)
	}
	return owners
}

// repoRoot is the folder with go.mod above this package (go test runs in the package folder).
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test folder")
		}
		dir = parent
	}
}
