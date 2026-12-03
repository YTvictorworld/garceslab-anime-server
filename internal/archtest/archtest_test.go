package archtest

import (
	"os"
	"path/filepath"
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

	violations, warnings := check(pkgs, owners)
	for _, w := range warnings {
		t.Log("warning:", w)
	}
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
