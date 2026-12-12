package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The tests below build small fake repositories (module "seanime") in a temporary folder and
// run the same loader and rules as TestArchitecture. cleanTree follows every rule; each case adds
// one file that breaks a rule and must produce exactly the listed violations. This is the "a
// pull request that breaks a rule fails" check of PLAN §8.2 (S-05), one case per rule.

// goSrc builds a Go file of package name that imports the given paths.
func goSrc(name string, imports ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n", name)
	if len(imports) > 0 {
		b.WriteString("\nimport (\n")
		for _, imp := range imports {
			fmt.Fprintf(&b, "\t_ %q\n", imp)
		}
		b.WriteString(")\n")
	}
	return b.String()
}

const (
	st      = "seanime/internal/modules/subtranslate"
	pm      = "seanime/internal/parked/manga"
	parking = "seanime/internal/shared/parking"
	echoV4  = "github.com/labstack/echo/v4"
	gormIO  = "gorm.io/gorm"
)

var testOwners = map[string][]string{
	"list_entries":           {"library"},
	"watch_history":          {"library"},
	"profiles":               {"profiles"},
	"profiles_meta":          {"profiles"},
	"subtitle_jobs":          {"subtranslate"},
	"settings":               {"settings", "parked/offline"},
	"torrentstream_settings": {"parked/torrentstream"},
}

// cleanTree uses every layer the way the rules allow, including the allowed exceptions
// (sentinel errors, //go:embed, test files, host importing core and parked code, …).
func cleanTree() map[string]string {
	return map[string]string{
		"main.go": goSrc("main", "seanime/internal/host"),

		// The pilot module, with every layer.
		"internal/modules/subtranslate/module.go": goSrc("subtranslate",
			st+"/application", st+"/contracts", st+"/infrastructure/sqlite", st+"/webapi",
			"seanime/internal/shared/eventbus", echoV4),
		"internal/modules/subtranslate/contracts/contracts.go":     goSrc("contracts", "context", "time", st+"/domain"),
		"internal/modules/subtranslate/contracts/events/events.go": goSrc("events", st+"/contracts", st+"/domain"),
		"internal/modules/subtranslate/domain/job.go": `package domain

import (
	"errors"
	"net/url"
	"strings"
)

// ErrNoTrack is a sentinel error: allowed.
var ErrNoTrack = errors.New("no track")

var errBusy = errors.New("busy")

const maxJobs = 3

var _ = strings.ToLower
var _ = url.Parse
`,
		"internal/modules/subtranslate/domain/ass/ass.go": goSrc("ass", st+"/domain"),
		// Tests may import anything, and may have package-level variables.
		"internal/modules/subtranslate/domain/job_test.go": goSrc("domain", "github.com/stretchr/testify/require", "net/http", gormIO, "seanime/internal/core") +
			"\nvar fixtures = map[string]int{}\n",
		"internal/modules/subtranslate/application/enqueue.go": goSrc("application", "context",
			st+"/contracts", st+"/domain", "seanime/internal/modules/releases/contracts") + `
type Job struct {
	ID int ` + "`json:\"id\"`" + `
}

var _ = (*Job)(nil)
`,
		"internal/modules/subtranslate/infrastructure/sqlite/store.go": goSrc("sqlite", gormIO, "github.com/glebarez/sqlite",
			st+"/application", st+"/domain", "seanime/internal/shared/sqlitex") + `
type jobRow struct {
	ID int ` + "`gorm:\"primaryKey\"`" + `
}

const migration = "CREATE TABLE IF NOT EXISTS subtitle_jobs (id INTEGER)"
const query = "SELECT id FROM subtitle_jobs WHERE status = ?"
const prose = "could not read the job from profiles or settings"
`,
		"internal/modules/subtranslate/webapi/handlers.go": goSrc("webapi", echoV4, "net/http",
			st+"/contracts", st+"/application", "seanime/internal/shared/httpx"),
		"internal/modules/subtranslate/eval/eval.go": goSrc("eval", st+"/domain"),

		// Other modules: contracts, data owners, an embedded asset.
		"internal/modules/releases/contracts/contracts.go": goSrc("contracts"),
		"internal/modules/library/contracts/contracts.go":  goSrc("contracts"),
		"internal/modules/library/infrastructure/sqlite/migrations.go": `package sqlite

// The documented exception: list_entries keeps its foreign key to profiles (PLAN §4.7 bis).
const createEntries = "CREATE TABLE list_entries (profile_id INTEGER REFERENCES profiles(id) ON DELETE CASCADE)"
`,
		"internal/modules/settings/infrastructure/sqlite/store.go": `package sqlite

const save = "UPDATE settings SET value = ? WHERE id = 1"
`,
		"internal/modules/webui/assets.go": `package webui

import "embed"

//go:embed dist
var dist embed.FS
`,
		// There is no line limit: a long file breaks no rule (CONTRIBUTING.md, "a file does one thing").
		"internal/modules/webui/long.go": "package webui\n" + strings.Repeat("\n", 3000),

		// host wires modules, may use core (legacy bridge), a parked feature's root and its models.
		"internal/host/run.go": goSrc("host", "seanime/internal/core", "seanime/internal/modules/subtranslate",
			"seanime/internal/modules/library/contracts", "seanime/internal/parked/manga/models"),
		"internal/host/parked.go": goSrc("host", "seanime/internal/parked/manga", "seanime/internal/parked/nakama"),

		// shared: technical code; sqlitex may use GORM.
		"internal/shared/sqlitex/open.go": goSrc("sqlitex", gormIO, "github.com/glebarez/sqlite"),
		"internal/shared/httpx/httpx.go":  goSrc("httpx", echoV4, "net/http"),

		// parked: a skeleton (module.go, README.md, contracts/, webapi/, models/); its models may
		// use GORM, its folders use each other. A skeleton without tables has no models/.
		"internal/parked/manga/README.md":                          "what it did, TODO, before-parking",
		"internal/parked/manga/module.go":                          goSrc("manga", pm+"/contracts", pm+"/webapi", parking, echoV4),
		"internal/parked/manga/contracts/contracts.go":             goSrc("contracts", "context", "seanime/internal/api/anilist"),
		"internal/parked/manga/contracts/downloader/downloader.go": goSrc("downloader"),
		"internal/parked/manga/webapi/manga.go":                    goSrc("webapi", pm+"/contracts", parking, echoV4),
		"internal/parked/manga/models/models.go":                   goSrc("models", gormIO),
		"internal/parked/nakama/README.md":                         "what it did, TODO, before-parking",
		"internal/parked/nakama/module.go":                         goSrc("nakama"),

		// Legacy code may use a module's contracts.
		"internal/core/app.go":               goSrc("core", "seanime/internal/modules/library/contracts"),
		"internal/handlers/handlers.go":      goSrc("handlers", "seanime/internal/modules/subtranslate/contracts", echoV4),
		"internal/handlers/handlers_test.go": goSrc("handlers", "seanime/internal/core", "seanime/internal/parked/nakama"),

		// Not read: never built (//go:build ignore), testdata, node_modules, _folders, nested modules.
		"internal/tools/gen.go":                    "//go:build ignore\n\n" + goSrc("main", st+"/application", "seanime/internal/core"),
		"internal/archtest/testdata/bad/bad.go":    goSrc("bad", "seanime/internal/core"),
		"seanime-web/node_modules/x/x.go":          goSrc("x", "seanime/internal/core"),
		"internal/_old/old.go":                     goSrc("old", "seanime/internal/core"),
		"tools/other/go.mod":                       "module other\n",
		"tools/other/main.go":                      goSrc("main", "seanime/internal/core"),
		"internal/modules/subtranslate/README.md":  "not Go",
		"internal/modules/subtranslate/.hidden.go": goSrc("subtranslate", "seanime/internal/core"),
	}
}

func runTree(t *testing.T, files map[string]string) []violation {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module seanime\n\ngo 1.27.1\n"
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
	return check(pkgs, testOwners)
}

func keys(vs []violation) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.key())
	}
	sort.Strings(out)
	return out
}

func TestCleanTreeHasNoViolations(t *testing.T) {
	for _, v := range runTree(t, cleanTree()) {
		t.Errorf("unexpected: %s", v)
	}
}

func TestEachRuleFailsWhenBroken(t *testing.T) {
	const (
		dom  = "internal/modules/subtranslate/domain"
		app  = "internal/modules/subtranslate/application"
		con  = "internal/modules/subtranslate/contracts"
		web  = "internal/modules/subtranslate/webapi"
		pbA  = "internal/modules/playback/application"
		pbI  = "internal/modules/playback/infrastructure/sqlite"
		hand = "internal/handlers"
	)
	cases := []struct {
		name string
		file string // added to cleanTree
		src  string
		want []string // violation keys, exactly
	}{
		// domain
		{"domain imports gorm", dom + "/bad.go", goSrc("domain", gormIO),
			[]string{"domain-imports " + dom + " gorm.io/gorm", "gorm " + dom + " gorm.io/gorm"}},
		{"domain imports echo", dom + "/bad.go", goSrc("domain", echoV4),
			[]string{"domain-imports " + dom + " " + echoV4}},
		{"domain imports net/http", dom + "/bad.go", goSrc("domain", "net/http"),
			[]string{"domain-imports " + dom + " net/http"}},
		{"domain imports os", dom + "/ass/bad.go", goSrc("ass", "os"),
			[]string{"domain-imports " + dom + "/ass os"}},
		{"domain imports database/sql", dom + "/bad.go", goSrc("domain", "database/sql"),
			[]string{"domain-imports " + dom + " database/sql"}},
		{"domain imports zerolog", dom + "/bad.go", goSrc("domain", "github.com/rs/zerolog"),
			[]string{"domain-imports " + dom + " github.com/rs/zerolog"}},
		{"domain imports internal/hook", dom + "/bad.go", goSrc("domain", "seanime/internal/hook"),
			[]string{"domain-imports " + dom + " internal/hook"}},
		{"domain imports its own contracts", dom + "/bad.go", goSrc("domain", st+"/contracts"),
			[]string{"domain-imports " + dom + " " + con}},
		{"domain imports another module's domain", dom + "/bad.go", goSrc("domain", "seanime/internal/modules/releases/domain"),
			[]string{"cross-module " + dom + " internal/modules/releases/domain", "domain-imports " + dom + " internal/modules/releases/domain"}},

		// application
		{"application imports its infrastructure", app + "/bad.go", goSrc("application", st+"/infrastructure/sqlite"),
			[]string{"application-imports " + app + " internal/modules/subtranslate/infrastructure/sqlite"}},
		{"application imports its webapi", app + "/bad.go", goSrc("application", st+"/webapi"),
			[]string{"application-imports " + app + " " + web}},
		{"application imports echo", app + "/bad.go", goSrc("application", echoV4),
			[]string{"application-imports " + app + " " + echoV4}},
		{"application imports gorm", app + "/bad.go", goSrc("application", gormIO),
			[]string{"application-imports " + app + " gorm.io/gorm", "gorm " + app + " gorm.io/gorm"}},

		// contracts
		{"contracts imports its application (cycle)", con + "/bad.go", goSrc("contracts", st+"/application"),
			[]string{"contracts-imports " + con + " " + app}},
		{"contracts may import another module's contracts", con + "/ok.go", goSrc("contracts", "seanime/internal/modules/releases/contracts"),
			nil},
		{"contracts may import a third-party package", con + "/ok.go", goSrc("contracts", "github.com/google/uuid", "github.com/rs/zerolog"),
			nil},
		{"contracts imports another module's application", con + "/bad.go", goSrc("contracts", "seanime/internal/modules/releases/application"),
			[]string{"contracts-imports " + con + " internal/modules/releases/application", "cross-module " + con + " internal/modules/releases/application"}},
		{"contracts imports another module's infrastructure", con + "/bad.go", goSrc("contracts", "seanime/internal/modules/library/infrastructure/sqlite"),
			[]string{"contracts-imports " + con + " internal/modules/library/infrastructure/sqlite", "cross-module " + con + " internal/modules/library/infrastructure/sqlite"}},
		{"contracts imports another module's root", con + "/bad.go", goSrc("contracts", "seanime/internal/modules/releases"),
			[]string{"contracts-imports " + con + " internal/modules/releases", "module-root " + con + " internal/modules/releases"}},
		{"contracts imports legacy code", con + "/bad.go", goSrc("contracts", "seanime/internal/util"),
			[]string{"contracts-imports " + con + " internal/util"}},
		{"contracts imports echo", con + "/bad.go", goSrc("contracts", echoV4),
			[]string{"contracts-imports " + con + " " + echoV4}},

		// webapi
		{"webapi imports its infrastructure", web + "/bad.go", goSrc("webapi", st+"/infrastructure/sqlite"),
			[]string{"webapi-imports " + web + " internal/modules/subtranslate/infrastructure/sqlite"}},

		// between modules
		{"module imports another module's application", pbA + "/bad.go", goSrc("application", st+"/application"),
			[]string{"cross-module " + pbA + " " + app}},
		{"module imports another module's models", pbI + "/bad.go", goSrc("sqlite", "seanime/internal/modules/library/infrastructure/sqlite/models"),
			[]string{"cross-module " + pbI + " internal/modules/library/infrastructure/sqlite/models"}},
		{"legacy code imports a module's domain", hand + "/bad.go", goSrc("handlers", st+"/domain"),
			[]string{"cross-module " + hand + " " + dom}},
		{"host imports a module's application", "internal/host/bad.go", goSrc("host", st+"/application"),
			[]string{"cross-module internal/host " + app}},
		{"module calls another module's New", pbA + "/bad.go", goSrc("application", st),
			[]string{"module-root " + pbA + " internal/modules/subtranslate"}},
		{"legacy code imports a module root", hand + "/bad.go", goSrc("handlers", st),
			[]string{"module-root " + hand + " internal/modules/subtranslate"}},

		// parked: who may import it
		{"handler calls Nakama (behind a build tag)", hand + "/nakama.go", "//go:build garceslab_full\n\n" + goSrc("handlers", "seanime/internal/parked/nakama"),
			[]string{"parked " + hand + " internal/parked/nakama"}},
		{"legacy code uses a parked feature's contracts", hand + "/bad.go", goSrc("handlers", "seanime/internal/parked/manga/contracts"),
			[]string{"parked " + hand + " internal/parked/manga/contracts"}},
		{"host imports a parked feature's contracts", "internal/host/bad.go", goSrc("host", "seanime/internal/parked/manga/contracts"),
			[]string{"parked internal/host internal/parked/manga/contracts"}},
		{"host mounts a parked feature's webapi itself", "internal/host/bad.go", goSrc("host", "seanime/internal/parked/manga/webapi"),
			[]string{"parked internal/host internal/parked/manga/webapi"}},
		{"parked feature uses another parked feature", "internal/parked/manga/contracts/bad.go", goSrc("contracts", "seanime/internal/parked/nakama"),
			[]string{"parked internal/parked/manga/contracts internal/parked/nakama"}},
		// parked: the skeleton's layout
		{"parked feature with an application folder", "internal/parked/manga/application/app.go", goSrc("application"),
			[]string{"parked internal/parked/manga/application layout"}},
		{"parked feature with a deeper folder", "internal/parked/manga/webapi/v2/x.go", goSrc("v2"),
			[]string{"parked internal/parked/manga/webapi/v2 layout"}},
		{"Go code directly in internal/parked", "internal/parked/parked.go", goSrc("parked"),
			[]string{"parked internal/parked layout"}},
		{"parked feature without a README", "internal/parked/report/module.go", goSrc("report"),
			[]string{"parked internal/parked/report README.md"}},
		{"parked feature without module.go", "internal/parked/report/contracts/contracts.go", goSrc("contracts"),
			[]string{"parked internal/parked/report module.go"}},
		{"module imports parked code", pbA + "/bad.go", goSrc("application", "seanime/internal/parked/nakama"),
			[]string{"parked " + pbA + " internal/parked/nakama"}},
		{"shared imports parked models", "internal/shared/httpx/bad.go", goSrc("httpx", "seanime/internal/parked/manga/models"),
			[]string{"parked internal/shared/httpx internal/parked/manga/models"}},

		// core
		{"new module asks for *core.App", pbA + "/bad.go", goSrc("application", "seanime/internal/core"),
			[]string{"core " + pbA + " internal/core"}},
		{"shared imports core", "internal/shared/httpx/bad.go", goSrc("httpx", "seanime/internal/core"),
			[]string{"core internal/shared/httpx internal/core"}},
		{"new legacy package imports core", "internal/newthing/x.go", goSrc("newthing", "seanime/internal/core"),
			[]string{"core internal/newthing internal/core"}},

		// shared
		{"shared knows a module", "internal/shared/httpx/bad.go", goSrc("httpx", "seanime/internal/modules/profiles/contracts"),
			[]string{"shared-imports internal/shared/httpx internal/modules/profiles/contracts"}},

		// data: gorm
		{"webapi uses gorm", web + "/bad.go", goSrc("webapi", gormIO),
			[]string{"gorm " + web + " gorm.io/gorm"}},
		{"module root uses gorm", "internal/modules/subtranslate/db.go", goSrc("subtranslate", "gorm.io/gorm/clause"),
			[]string{"gorm internal/modules/subtranslate gorm.io/gorm/clause"}},
		{"shared outside sqlitex uses the sqlite driver", "internal/shared/httpx/bad.go", goSrc("httpx", "github.com/glebarez/sqlite"),
			[]string{"gorm internal/shared/httpx github.com/glebarez/sqlite"}},
		{"parked logic (not models) uses gorm", "internal/parked/manga/bad.go", goSrc("manga", gormIO),
			[]string{"gorm internal/parked/manga gorm.io/gorm"}},
		{"host uses gorm", "internal/host/bad.go", goSrc("host", gormIO),
			[]string{"gorm internal/host gorm.io/gorm"}},
		{"new legacy package uses gorm", "internal/newthing/x.go", goSrc("newthing", gormIO),
			[]string{"gorm internal/newthing gorm.io/gorm"}},

		// data: GORM models in ports and contracts
		{"contracts exposes a GORM model", con + "/model.go", "package contracts\n\ntype Job struct {\n\tID int `gorm:\"primaryKey\" json:\"id\"`\n}\n",
			[]string{"gorm-types " + con + "/model.go ID"}},
		{"port returns a struct with a GORM tag", app + "/ports.go", "package application\n\ntype Row struct {\n\tBase `gorm:\"embedded\"`\n}\n\ntype Base struct{}\n",
			[]string{"gorm-types " + app + "/ports.go Base"}},

		// data: SQL strings (best effort)
		{"SQL reads another owner's table", pbI + "/q.go", "package sqlite\n\nconst q = \"SELECT * FROM list_entries WHERE profile_id = ?\"\n",
			[]string{"sql-tables " + pbI + "/q.go list_entries"}},
		{"SQL writes another owner's table", pbI + "/q.go", "package sqlite\n\nconst q = `INSERT INTO watch_history (a) VALUES (?)`\nconst r = \"UPDATE profiles SET name = ?\"\n",
			[]string{"sql-tables " + pbI + "/q.go profiles", "sql-tables " + pbI + "/q.go watch_history"}},
		{"SQL joins another owner's table", pbA + "/q.go", "package application\n\nfunc q() string { return \"SELECT 1 FROM sessions s JOIN `profiles` p ON p.id = s.profile_id\" }\n",
			[]string{"sql-tables " + pbA + "/q.go profiles"}},
		{"migration creates another owner's table", pbI + "/m.go", "package sqlite\n\nconst m = \"CREATE TABLE IF NOT EXISTS profiles_meta (k TEXT)\"\n",
			[]string{"sql-tables " + pbI + "/m.go profiles_meta"}},
		{"SQL reads a parked feature's table", pbI + "/q.go", "package sqlite\n\nconst q = \"DELETE FROM \\\"torrentstream_settings\\\"\"\n",
			[]string{"sql-tables " + pbI + "/q.go torrentstream_settings"}},
		{"SQL with UPDATE OR IGNORE and a schema name", pbI + "/q.go", "package sqlite\n\nconst q = \"UPDATE OR IGNORE watch_history SET a = 1\"\nconst r = \"INSERT INTO main.\\\"list_entries\\\" (a) VALUES (1)\"\n",
			[]string{"sql-tables " + pbI + "/q.go list_entries", "sql-tables " + pbI + "/q.go watch_history"}},
		{"SQL names a table with two owners, neither this module", pbI + "/q.go", "package sqlite\n\nconst q = \"SELECT * FROM settings\"\n",
			[]string{"sql-tables " + pbI + "/q.go settings"}},

		// globals
		{"package-level cache", app + "/cache.go", "package application\n\nvar cache = map[string]int{}\n",
			[]string{"globals " + app + "/cache.go cache"}},
		{"grouped package-level variables", dom + "/vars.go", "package domain\n\nvar (\n\ta, b int\n\terrorsSeen int\n)\n",
			[]string{"globals " + dom + "/vars.go a", "globals " + dom + "/vars.go b", "globals " + dom + "/vars.go errorsSeen"}},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := cleanTree()
			if _, exists := files[tc.file]; exists {
				t.Fatalf("%s is already in cleanTree", tc.file)
			}
			files[tc.file] = tc.src
			violations := runTree(t, files)
			got := keys(violations)
			want := append([]string(nil), tc.want...)
			sort.Strings(want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("violations:\n  got  %q\n  want %q", got, want)
			}
			for _, v := range violations {
				if v.file == "" || v.why == "" {
					t.Errorf("violation without a file or a reason: %#v", v)
				}
			}
		})
		for _, k := range tc.want {
			covered[strings.Fields(k)[0]] = true
		}
	}
	for _, r := range allRules {
		if !covered[r] {
			t.Errorf("rule %s has no failing case", r)
		}
	}
}

func TestLoadRepoChecksTheModule(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRepo(root); err == nil || !strings.Contains(err.Error(), `want "seanime"`) {
		t.Fatalf("want a module path error, got %v", err)
	}
}

func TestAllowlist(t *testing.T) {
	v1 := violation{rule: ruleCore, where: "internal/handlers", what: "internal/core"}
	v2 := violation{rule: ruleGorm, where: "internal/plugin", what: "gorm.io/gorm"}

	allow, errs := parseAllowlist("# comment\n\ncore internal/handlers internal/core\ngorm internal/database/db gorm.io/gorm\n")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	unexpected, stale := applyAllowlist([]violation{v1, v2}, allow)
	if len(unexpected) != 1 || unexpected[0].key() != v2.key() {
		t.Errorf("a listed violation passes and an unlisted one fails; got %v", unexpected)
	}
	if len(stale) != 1 || !strings.HasPrefix(stale[0], "gorm internal/database/db gorm.io/gorm (line 4)") {
		t.Errorf("an entry that matches nothing is stale; got %q", stale)
	}

	bad := []struct{ text, want string }{
		{"core internal/handlers\n", "want \"<rule> <where> <what>\""},
		{"nope internal/handlers internal/core\n", "unknown rule"},
		{"gorm internal/b x\ngorm internal/a x\n", "not sorted"},
		{"gorm internal/a x\ngorm internal/a x\n", "duplicate"},
		{"gorm internal/modules/library/application gorm.io/gorm\n", "is new code"},
		{"core internal/shared/httpx internal/core\n", "is new code"},
		{"core internal/host internal/core\n", "is new code"},
		{"gorm internal/parked/manga gorm.io/gorm\n", "is new code"},
	}
	for _, b := range bad {
		_, errs := parseAllowlist(b.text)
		if len(errs) == 0 || !strings.Contains(fmt.Sprint(errs), b.want) {
			t.Errorf("%q: want an error with %q, got %v", b.text, b.want, errs)
		}
	}
}

func TestTableOwners(t *testing.T) {
	owners, errs := parseTableOwners("# c\na.db t1 library\nb.db t1 parked/offline\na.db t2 profiles\n")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if strings.Join(owners["t1"], ",") != "library,parked/offline" || strings.Join(owners["t2"], ",") != "profiles" {
		t.Errorf("got %v", owners)
	}
	bad := []struct{ text, want string }{
		{"a.db t1\n", "want \"<database> <table> <owner>\""},
		{"a t1 library\n", "ending in .db"},
		{"a.db T1 library\n", "bad table name"},
		{"a.db t1 Library\n", "bad owner"},
		{"a.db t1 modules/library\n", "bad owner"},
		{"a.db t1 library\na.db t1 profiles\n", "already has an owner"},
	}
	for _, b := range bad {
		_, errs := parseTableOwners(b.text)
		if len(errs) == 0 || !strings.Contains(fmt.Sprint(errs), b.want) {
			t.Errorf("%q: want an error with %q, got %v", b.text, b.want, errs)
		}
	}
}
