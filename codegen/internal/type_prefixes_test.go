package codegen

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Packages that exist today keep the prefix they had when it was chosen by package name only.
func TestTSPrefixForPackage_TodayPathsKeepTheirPrefix(t *testing.T) {
	cases := []struct {
		importPath, pkgName, want string
	}{
		{"seanime/internal/api/anilist", "anilist", "AL_"},
		{"seanime/internal/database/models", "models", "Models_"},
		{"seanime/internal/debrid/client", "debrid_client", "DebridClient_"},
		{"seanime/internal/debrid/debrid", "debrid", "Debrid_"},
		{"seanime/internal/extension/hibike/customsource", "hibikecustomsource", "HibikeCustomSource_"},
		{"seanime/internal/episodetags", "episodetags", "EpisodeTags_"},
		{"seanime/internal/titleindex", "titleindex", "TitleIndex_"},
		{"seanime/internal/tvupdates", "tvupdates", "TVUpdates_"},
		{"seanime/internal/handlers", "handlers", ""},
		{"seanime/internal/profiles", "profiles", ""},
		{"seanime/internal/core", "core", "INTERNAL_"},
		// A folder that merely starts with "modules" is not internal/modules.
		{"seanime/internal/modulesx/foo", "foo", ""},
	}
	for _, c := range cases {
		got, err := tsPrefixForPackage(c.importPath, c.pkgName)
		require.NoError(t, err, c.importPath)
		require.Equal(t, c.want, got, c.importPath)
		require.Equal(t, c.pkgName, packageKey(c.importPath, c.pkgName), "the JSON key stays the package name")
	}
}

// Every package under internal/ today resolves without error and keeps its package name as key,
// so public_structs.json and the TypeScript names can't change because of the path rule.
func TestNewFileScope_EveryPackageTodayIsUnchanged(t *testing.T) {
	err := filepath.Walk(filepath.Join("..", "..", "internal"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		if strings.Contains(filepath.ToSlash(path), "/internal/modules/") || strings.Contains(filepath.ToSlash(path), "/internal/parked/") {
			return nil // the new layout and the parked features are covered by the tests below
		}
		structs, err := getGoStructsFromFile(path, info)
		require.NoError(t, err, path)
		for _, s := range structs {
			require.Equal(t, typePrefixesByPackage[s.Package]+s.Name, s.FormattedName, path)
			require.NotContains(t, s.Package, "/", path)
		}
		return nil
	})
	require.NoError(t, err)
}

func TestModuleTypePrefixesAreUnique(t *testing.T) {
	paths := map[string]bool{}
	modulePrefixes := map[string]string{}
	for _, rule := range moduleTypePrefixes {
		root := layoutRoot(rule.ImportPath)
		require.NotEmpty(t, root, "%s is not under %s", rule.ImportPath, layoutRoots)
		require.NotContains(t, rule.ImportPath, ".", rule.ImportPath)
		require.False(t, strings.HasSuffix(rule.ImportPath, "/"), rule.ImportPath)
		require.False(t, paths[rule.ImportPath], "duplicate row %s", rule.ImportPath)
		paths[rule.ImportPath] = true

		// One row per module (internal/modules/<module>) or parked feature
		// (internal/parked/<feature>) with its own non-empty prefix. Deeper rows may reuse an
		// old prefix (or "") to keep a moved package's names.
		if strings.Count(strings.TrimPrefix(rule.ImportPath, root+"/"), "/") == 0 {
			if root == parkedImportPath && rule.TSPrefix == "" {
				// A parked feature whose old package had no prefix keeps its old (unprefixed)
				// names; checkTypescriptNamesAreUnique still catches a clash.
				continue
			}
			require.NotEmpty(t, rule.TSPrefix, rule.ImportPath)
			other, dup := modulePrefixes[rule.TSPrefix]
			require.False(t, dup, "%s and %s share the prefix %q", other, rule.ImportPath, rule.TSPrefix)
			modulePrefixes[rule.TSPrefix] = rule.ImportPath
		}
	}
}

func TestTSPrefixForPackage_ModulesByPathNotByName(t *testing.T) {
	// Same package names, two modules: different prefixes and different keys.
	for _, layer := range []string{"domain", "contracts", "webapi", "application", "infrastructure/sqlite"} {
		pkg := filepath.Base(layer)
		a, err := tsPrefixForPackage(modulesImportPath+"/episodetags/"+layer, pkg)
		require.NoError(t, err)
		b, err := tsPrefixForPackage(modulesImportPath+"/titleindex/"+layer, pkg)
		require.NoError(t, err)
		require.Equal(t, "EpisodeTags_", a)
		require.Equal(t, "TitleIndex_", b)
		require.NotEqual(t, packageKey(modulesImportPath+"/episodetags/"+layer, pkg), packageKey(modulesImportPath+"/titleindex/"+layer, pkg))
	}
	// The module root (module.go) too.
	got, err := tsPrefixForPackage(modulesImportPath+"/tvupdates", "tvupdates")
	require.NoError(t, err)
	require.Equal(t, "TVUpdates_", got)
	require.Equal(t, "modules/tvupdates/domain", packageKey(modulesImportPath+"/tvupdates/domain", "domain"))
}

func TestTSPrefixForPackage_LongestRowWins(t *testing.T) {
	old := moduleTypePrefixes
	t.Cleanup(func() { moduleTypePrefixes = old })
	moduleTypePrefixes = []typePrefixRule{
		{ImportPath: modulesImportPath + "/playback", TSPrefix: "Playback_"},
		{ImportPath: modulesImportPath + "/playback/infrastructure/directstream", TSPrefix: "Directstream_"},
	}
	got, err := tsPrefixForPackage(modulesImportPath+"/playback/infrastructure/directstream", "directstream")
	require.NoError(t, err)
	require.Equal(t, "Directstream_", got)
	got, err = tsPrefixForPackage(modulesImportPath+"/playback/domain", "domain")
	require.NoError(t, err)
	require.Equal(t, "Playback_", got)
	// "playbackx" is another module, not a sub-folder of "playback".
	_, err = tsPrefixForPackage(modulesImportPath+"/playbackx/domain", "domain")
	require.Error(t, err)
}

// Packages moved into a module keep the prefix they had by package name (S-17b).
func TestTSPrefixForPackage_MovedPackagesKeepTheirPrefix(t *testing.T) {
	cases := []struct {
		importPath, pkgName, want string
	}{
		{modulesImportPath + "/catalog/contracts/anilist", "anilist", "AL_"},
		{modulesImportPath + "/catalog/contracts/metadata", "metadata", "Metadata_"},
		{modulesImportPath + "/catalog/contracts/platform", "platform", ""},
		{modulesImportPath + "/catalog/contracts/anime", "anime", "Anime_"},
		{modulesImportPath + "/extensions/contracts", "extension", "Extension_"},
		{modulesImportPath + "/extensions/contracts/hibike/customsource", "hibikecustomsource", "HibikeCustomSource_"},
		{modulesImportPath + "/extensions/contracts/hibike/tracker", "hibiketracker", ""},
		// The plugin API (S-18b (b)); plugin and prompt got a prefix in #298 (internal types only).
		{modulesImportPath + "/extensions/application/plugin", "plugin", "Plugin_"},
		{modulesImportPath + "/extensions/application/plugin/prompt", "prompt", "PluginPrompt_"},
		{modulesImportPath + "/extensions/application/plugin/ui", "plugin_ui", "PluginUI_"},
	}
	for _, c := range cases {
		got, err := tsPrefixForPackage(c.importPath, c.pkgName)
		require.NoError(t, err, c.importPath)
		require.Equal(t, c.want, got, c.importPath)
	}
}

// The extensions module's rows are exact for its root and webapi (S-18b): a new package of the
// module is an error until it gets a row, instead of taking the contracts' Extension_ prefix.
func TestTSPrefixForPackage_ExactRows(t *testing.T) {
	got, err := tsPrefixForPackage(modulesImportPath+"/extensions", "extensions")
	require.NoError(t, err)
	require.Equal(t, "Extensions_", got)
	got, err = tsPrefixForPackage(modulesImportPath+"/extensions/webapi", "webapi")
	require.NoError(t, err)
	require.Equal(t, "", got)
	got, err = tsPrefixForPackage(modulesImportPath+"/extensions/contracts/hook_resolver", "hook_resolver")
	require.NoError(t, err)
	require.Equal(t, "", got)
	_, err = tsPrefixForPackage(modulesImportPath+"/extensions/domain", "domain")
	require.Error(t, err)
}

func TestTSPrefixForPackage_UnknownModuleIsAnError(t *testing.T) {
	_, err := tsPrefixForPackage(modulesImportPath+"/nosuchmodule/domain", "domain")
	require.Error(t, err)
	require.Contains(t, err.Error(), `"seanime/internal/modules/nosuchmodule"`)
	require.Contains(t, err.Error(), "moduleTypePrefixes")

	_, err = tsPrefixForPackage(modulesImportPath+"/episodetags/v1.2/domain", "domain")
	require.Error(t, err, "a dot would break pkg.Type references")
}

// writeFiles creates a throwaway module "seanime" with the given files.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module seanime\n\ngo 1.27\n"
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	return root
}

func structsOf(t *testing.T, path string) []*GoStruct {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	structs, err := getGoStructsFromFile(path, info)
	require.NoError(t, err)
	return structs
}

func TestGetGoStructsFromFile_ModulesWithTheSamePackageName(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/modules/episodetags/domain/job.go": "package domain\n\ntype Job struct {\n\tID string `json:\"id\"`\n}\n",
		"internal/modules/titleindex/domain/job.go":  "package domain\n\ntype Job struct {\n\tID string `json:\"id\"`\n}\n",
		"internal/modules/titleindex/contracts/status.go": `package contracts

import (
	"seanime/internal/database/models"
	tidomain "seanime/internal/modules/titleindex/domain"
	"seanime/internal/modules/episodetags/domain"
)

type Status struct {
	Current *tidomain.Job ` + "`json:\"current\"`" + `
	Tags []domain.Job ` + "`json:\"tags\"`" + `
	Settings *models.Settings ` + "`json:\"settings\"`" + `
	Own Kind ` + "`json:\"own\"`" + `
}

type Kind string
`,
	})

	a := structsOf(t, filepath.Join(root, "internal/modules/episodetags/domain/job.go"))
	b := structsOf(t, filepath.Join(root, "internal/modules/titleindex/domain/job.go"))
	require.Equal(t, "EpisodeTags_Job", a[0].FormattedName)
	require.Equal(t, "TitleIndex_Job", b[0].FormattedName)
	require.Equal(t, "modules/episodetags/domain", a[0].Package)
	require.Equal(t, "modules/titleindex/domain", b[0].Package)

	// References go to the right module, through an alias or the folder name.
	c := structsOf(t, filepath.Join(root, "internal/modules/titleindex/contracts/status.go"))
	fields := map[string]*GoStructField{}
	for _, f := range c[0].Fields {
		fields[f.Name] = f
	}
	require.Equal(t, "TitleIndex_Status", c[0].FormattedName)
	require.Equal(t, "modules/titleindex/domain.Job", fields["Current"].UsedStructType)
	require.Equal(t, "TitleIndex_Job", fields["Current"].TypescriptType)
	require.Equal(t, "modules/episodetags/domain.Job", fields["Tags"].UsedStructType)
	require.Equal(t, "Array<EpisodeTags_Job>", fields["Tags"].TypescriptType)
	// Packages outside internal/modules still resolve by name.
	require.Equal(t, "models.Settings", fields["Settings"].UsedStructType)
	require.Equal(t, "Models_Settings", fields["Settings"].TypescriptType)
	// Unqualified types are the file's own package.
	require.Equal(t, "modules/titleindex/contracts.Kind", fields["Own"].UsedStructType)
	require.Equal(t, "TitleIndex_Kind", fields["Own"].TypescriptType)
}

func TestGetGoStructsFromFile_UnknownModuleIsAnError(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/modules/newthing/domain/a.go": "package domain\n\ntype A struct{}\n",
		"internal/legacy/b.go":                  "package legacy\n\nimport \"seanime/internal/modules/newthing/contracts\"\n\ntype B struct {\n\tX contracts.X\n}\n",
	})
	for _, f := range []string{"internal/modules/newthing/domain/a.go", "internal/legacy/b.go"} {
		path := filepath.Join(root, f)
		info, err := os.Stat(path)
		require.NoError(t, err)
		_, err = getGoStructsFromFile(path, info)
		require.Error(t, err, f)
		require.Contains(t, err.Error(), `add a row for "seanime/internal/modules/newthing"`, f)
	}
}

// A parked feature (internal/parked/<feature>) is named by path like a module, and keeps the
// prefix its package had before it was parked.
func TestTSPrefixForPackage_ParkedFeatures(t *testing.T) {
	old := moduleTypePrefixes
	t.Cleanup(func() { moduleTypePrefixes = old })
	moduleTypePrefixes = append([]typePrefixRule{}, old...)
	moduleTypePrefixes = append(moduleTypePrefixes, typePrefixRule{ImportPath: parkedImportPath + "/report", TSPrefix: "Report_"})

	got, err := tsPrefixForPackage(parkedImportPath+"/report/contracts", "contracts")
	require.NoError(t, err)
	require.Equal(t, "Report_", got)
	require.Equal(t, "parked/report/contracts", packageKey(parkedImportPath+"/report/contracts", "contracts"))
	require.Equal(t, "Report_", getTypePrefix("parked/report/contracts"))

	_, err = tsPrefixForPackage(parkedImportPath+"/nosuchfeature/contracts", "contracts")
	require.Error(t, err)
	require.Contains(t, err.Error(), `add a row for "seanime/internal/parked/nosuchfeature"`)
	// A folder that merely starts with "parked" is legacy code.
	got, err = tsPrefixForPackage("seanime/internal/parkedx/anilist", "anilist")
	require.NoError(t, err)
	require.Equal(t, "AL_", got, "legacy rule: by package name")
}

// A parked feature's webapi is read like a module's: only @route functions, no test files, and
// its types resolve to the feature's prefix.
func TestGenerateHandlers_ParkedWebapi(t *testing.T) {
	old := moduleTypePrefixes
	t.Cleanup(func() { moduleTypePrefixes = old })
	moduleTypePrefixes = append([]typePrefixRule{}, old...)
	moduleTypePrefixes = append(moduleTypePrefixes, typePrefixRule{ImportPath: parkedImportPath + "/report", TSPrefix: "Report_"})

	root := writeFiles(t, map[string]string{
		"internal/handlers/a.go":                     "package handlers\n",
		"internal/parked/report/contracts/report.go": "package contracts\n\ntype IssueReport struct {\n\tID string `json:\"id\"`\n}\n",
		"internal/parked/report/webapi/report.go": `package webapi

import "seanime/internal/parked/report/contracts"

// NewHandler is a helper, not an endpoint.
func NewHandler() *Handler { return &Handler{} }

// HandleDecompressIssueReport
//
//	@summary decompresses a report.
//	@route /api/v1/report/issue/decompress [POST]
//	@returns contracts.IssueReport
func (h *Handler) HandleDecompressIssueReport() error {
	type body struct {
		Report contracts.IssueReport ` + "`json:\"report\"`" + `
	}
	return nil
}
`,
		"internal/parked/report/webapi/report_test.go": "package webapi\n\n// TestX checks.\nfunc TestX(t *testing.T) {}\n",
	})
	internal := filepath.Join(root, "internal")
	require.Equal(t, []string{filepath.Join(internal, "handlers"), filepath.Join(internal, "parked/report/webapi")}, HandlerDirs(internal))

	out := filepath.Join(root, "generated")
	GenerateHandlers(HandlerDirs(internal), out)
	handlers := LoadHandlers(filepath.Join(out, "handlers.json"))
	require.Len(t, handlers, 1)
	h := handlers[0]
	require.Equal(t, "HandleDecompressIssueReport", h.Name)
	require.Equal(t, "report.go", h.Filename, "the web groups endpoints by file name: REPORT")
	require.Equal(t, "parked/report/contracts.IssueReport", h.Api.ReturnGoType)
	require.Equal(t, "Report_IssueReport", h.Api.ReturnTypescriptType)
	require.Equal(t, "Report_IssueReport", h.Api.BodyFields[0].TypescriptType)

	s := structsOf(t, filepath.Join(root, "internal/parked/report/contracts/report.go"))
	require.Equal(t, "Report_IssueReport", s[0].FormattedName)
	require.Equal(t, "parked/report/contracts", s[0].Package)
}

func TestHandlerDirs(t *testing.T) {
	// Without internal/handlers (the server's tree since refactor step S-19 (b)): only the
	// modules' and parked features' webapi folders.
	bare := filepath.Join(writeFiles(t, map[string]string{"internal/modules/titleindex/webapi/a.go": "package webapi\n"}), "internal")
	require.Equal(t, []string{filepath.Join(bare, "modules/titleindex/webapi")}, HandlerDirs(bare))

	root := writeFiles(t, map[string]string{"internal/handlers/a.go": "package handlers\n"})
	internal := filepath.Join(root, "internal")
	// No internal/modules yet: only internal/handlers.
	require.Equal(t, []string{filepath.Join(internal, "handlers")}, HandlerDirs(internal))

	for _, d := range []string{"modules/titleindex/webapi", "modules/episodetags/webapi", "modules/tvupdates/domain"} {
		require.NoError(t, os.MkdirAll(filepath.Join(internal, d), 0o755))
	}
	require.Equal(t, []string{
		filepath.Join(internal, "handlers"),
		filepath.Join(internal, "modules/episodetags/webapi"),
		filepath.Join(internal, "modules/titleindex/webapi"),
	}, HandlerDirs(internal))
}

const webapiFile = `package webapi

import (
	"seanime/internal/modules/titleindex/contracts"
)

// HandleGetIndexStatus
//
//	@summary returns the status.
//	@route /api/v1/title-index/status [GET]
//	@returns contracts.Status
func (h *Handlers) HandleGetIndexStatus() error {
	type body struct {
		Filter contracts.Filter ` + "`json:\"filter\"`" + `
		Kind   Kind             ` + "`json:\"kind\"`" + `
	}
	return nil
}
`

func TestGenerateHandlers_ModuleWebapi(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/handlers/search.go": `package handlers

// HandleSearch
//
//	@summary searches.
//	@route /api/v1/search [POST]
//	@returns []anilist.BaseAnime
func (h *Handler) HandleSearch() error {
	type body struct {
		Query string ` + "`json:\"query\"`" + `
		Media *anilist.BaseAnime ` + "`json:\"media\"`" + `
	}
	return nil
}
`,
		"internal/modules/titleindex/webapi/title_index.go": webapiFile,
	})
	out := filepath.Join(root, "generated")
	GenerateHandlers(HandlerDirs(filepath.Join(root, "internal")), out)

	handlers := LoadHandlers(filepath.Join(out, "handlers.json"))
	require.Len(t, handlers, 2)

	legacy := handlers[0]
	require.Equal(t, "HandleSearch", legacy.Name)
	require.Equal(t, "[]anilist.BaseAnime", legacy.Api.Returns)
	require.Equal(t, "Array<AL_BaseAnime>", legacy.Api.ReturnTypescriptType)
	require.Equal(t, "anilist.BaseAnime", legacy.Api.BodyFields[1].UsedStructType)
	require.Equal(t, "AL_BaseAnime", legacy.Api.BodyFields[1].TypescriptType)

	mod := handlers[1]
	require.Equal(t, "HandleGetIndexStatus", mod.Name)
	require.Equal(t, "title_index.go", mod.Filename)
	require.Equal(t, "modules/titleindex/contracts.Status", mod.Api.ReturnGoType)
	require.Equal(t, "TitleIndex_Status", mod.Api.ReturnTypescriptType)
	require.Equal(t, "modules/titleindex/contracts.Filter", mod.Api.BodyFields[0].UsedStructType)
	require.Equal(t, "TitleIndex_Filter", mod.Api.BodyFields[0].TypescriptType)
	require.Equal(t, "TitleIndex_Kind", mod.Api.BodyFields[1].TypescriptType)
}

func TestGenerateHandlers_SameRouteFileNameInTwoFoldersIsAnError(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/handlers/title_index.go":                  strings.Replace(webapiFile, "package webapi", "package handlers", 1),
		"internal/modules/titleindex/webapi/title_index.go": webapiFile,
	})
	handlers := []*RouteHandler{}
	seen := map[string]string{}
	internal := filepath.Join(root, "internal")
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "handlers"), &handlers, seen))
	err := generateHandlersFromDir(filepath.Join(internal, "modules/titleindex/webapi"), &handlers, seen)
	require.Error(t, err)
	require.Contains(t, err.Error(), "same name")
}

// A parked feature's webapi may reuse the file name of a legacy route file: its routes join that
// web group (the endpoint used to be there). Two legacy or module files still can't.
func TestGenerateHandlers_ParkedWebapiJoinsALegacyGroup(t *testing.T) {
	old := moduleTypePrefixes
	t.Cleanup(func() { moduleTypePrefixes = old })
	moduleTypePrefixes = append([]typePrefixRule{}, old...)
	moduleTypePrefixes = append(moduleTypePrefixes, typePrefixRule{ImportPath: parkedImportPath + "/playground", TSPrefix: ""})

	legacy := "package handlers\n\n// HandleListExtensions\n//\n//\t@summary lists.\n//\t@route /api/v1/extensions/list [GET]\n//\t@returns bool\nfunc (h *Handler) HandleListExtensions() error { return nil }\n"
	parked := "package webapi\n\n// HandleRunExtensionPlaygroundCode\n//\n//\t@summary runs.\n//\t@route /api/v1/extensions/playground/run [POST]\n//\t@returns bool\nfunc (h *Handler) HandleRunExtensionPlaygroundCode() error { return nil }\n"
	root := writeFiles(t, map[string]string{
		"internal/handlers/extensions.go":                 legacy,
		"internal/parked/playground/webapi/extensions.go": parked,
	})
	handlers := []*RouteHandler{}
	seen := map[string]string{}
	internal := filepath.Join(root, "internal")
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "handlers"), &handlers, seen))
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "parked/playground/webapi"), &handlers, seen))
	require.Len(t, handlers, 2)
	require.Equal(t, handlers[0].Filename, handlers[1].Filename, "same group: API_ENDPOINTS.EXTENSIONS")
}

// The profile's data group was split between two modules in refactor step S-12: both webapi
// files keep the name profiles_data.go and share API_ENDPOINTS.PROFILES_DATA. Any other name, or a
// legacy file with that name, is still an error.
func TestGenerateHandlers_SplitProfilesDataGroup(t *testing.T) {
	route := func(name, path string) string {
		return "package webapi\n\n// " + name + "\n//\n//\t@summary x.\n//\t@route " + path + " [GET]\n//\t@returns bool\nfunc (h *Handler) " + name + "() error { return nil }\n"
	}
	root := writeFiles(t, map[string]string{
		"internal/modules/library/webapi/profiles_data.go":  route("HandleGetMyCustomLists", "/api/v1/profiles/me/lists"),
		"internal/modules/profiles/webapi/profiles_data.go": route("HandleGetMyProfileSettings", "/api/v1/profiles/me/settings"),
		"internal/modules/library/webapi/other.go":          route("HandleA", "/api/v1/a"),
		"internal/modules/profiles/webapi/other.go":         route("HandleB", "/api/v1/b"),
		"internal/handlers/profiles_data.go":                strings.Replace(route("HandleC", "/api/v1/c"), "package webapi", "package handlers", 1),
	})
	internal := filepath.Join(root, "internal")
	handlers := []*RouteHandler{}
	seen := map[string]string{}
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "modules/library/webapi"), &handlers, seen))
	require.Error(t, generateHandlersFromDir(filepath.Join(internal, "modules/profiles/webapi"), &handlers, seen), "other.go is in both")

	handlers, seen = []*RouteHandler{}, map[string]string{}
	require.NoError(t, os.Remove(filepath.Join(internal, "modules/profiles/webapi/other.go")))
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "modules/library/webapi"), &handlers, seen))
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "modules/profiles/webapi"), &handlers, seen))
	err := generateHandlersFromDir(filepath.Join(internal, "handlers"), &handlers, seen)
	require.Error(t, err, "a legacy file can't join the split group")
	require.Contains(t, err.Error(), "same name")

	require.True(t, splitGroupOnPurpose("profiles_data.go", "internal/modules/library/webapi", "/abs/internal/modules/profiles/webapi"))
	require.False(t, splitGroupOnPurpose("profiles_data.go", "internal/modules/library/webapi/x", "internal/modules/profiles/webapi"))
	require.False(t, splitGroupOnPurpose("profiles.go", "internal/modules/library/webapi", "internal/modules/profiles/webapi"))
}

// Only the library + profiles pair may share profiles_data.go: any other module pair, the same
// module twice, a legacy folder or a folder that only looks like a module's is a name clash.
func TestSplitGroupOnPurposeIsOnlyTheLibraryAndProfilesPair(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"internal/modules/library/webapi", "internal/modules/profiles/webapi", true},
		{"/abs/internal/modules/profiles/webapi", "/abs/internal/modules/library/webapi", true},
		{`C:\src\internal\modules\profiles\webapi`, "internal/modules/library/webapi", filepath.Separator == '\\'},
		{"internal/modules/catalog/webapi", "internal/modules/profiles/webapi", false},
		{"internal/modules/library/webapi", "internal/modules/debrid/webapi", false},
		{"internal/modules/profiles/webapi", "internal/modules/profiles/webapi", false},
		{"internal/modules/library/webapi", "internal/handlers", false},
		{"internal/modules/library/webapi", "internal/parked/profiles/webapi", false},
		{"internal/modules/library/webapi", "internal/modules/profiles/webapi/x", false},
		{"internal/modules/library/webapi", "internal/modules/profiles", false},
		{"internal/modules/library/webapi", "/abs/notinternal/modules/profiles/webapi", false},
		{"internal/modules/library/webapi", "internal/modules//webapi", false},
	} {
		require.Equal(t, c.want, splitGroupOnPurpose("profiles_data.go", c.a, c.b), "%s + %s", c.a, c.b)
		require.False(t, splitGroupOnPurpose("other.go", c.a, c.b), "other.go: %s + %s", c.a, c.b)
		require.False(t, splitGroupOnPurpose("debrid.go", c.a, c.b), "debrid.go: %s + %s", c.a, c.b)
	}
}

// The debrid group was split in refactor step S-15 (d): the stream routes are the playback
// module's; the rest was internal/handlers/debrid.go until S-19 (b) moved it to the debrid
// module's webapi. Only that pair may share debrid.go.
func TestSplitGroupOnPurposeDebridIsOnlyTheDebridAndPlaybackPair(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"internal/modules/debrid/webapi", "internal/modules/playback/webapi", true},
		{"/abs/internal/modules/playback/webapi", "/abs/internal/modules/debrid/webapi", true},
		{"internal/handlers", "internal/modules/playback/webapi", false},
		{"internal/handlers", "internal/modules/debrid/webapi", false},
		{"internal/modules/debrid/webapi", "internal/modules/playback/webapi/x", false},
		{"internal/modules/debrid/webapi/x", "internal/modules/playback/webapi", false},
		{"internal/modules/library/webapi", "internal/modules/playback/webapi", false},
		{"internal/modules/playback/webapi", "internal/modules/playback/webapi", false},
		{"internal/modules/debrid/webapi", "internal/modules/debrid/webapi", false},
		{"internal/modules/debrid/webapi", "internal/parked/playback/webapi", false},
	} {
		require.Equal(t, c.want, splitGroupOnPurpose("debrid.go", c.a, c.b), "%s + %s", c.a, c.b)
		require.False(t, splitGroupOnPurpose("profiles_data.go", c.a, c.b), "profiles_data.go: %s + %s", c.a, c.b)
	}

	route := func(pkg, name, path string) string {
		return "package " + pkg + "\n\n// " + name + "\n//\n//\t@summary x.\n//\t@route " + path + " [POST]\n//\t@returns bool\nfunc (h *Handler) " + name + "() error { return nil }\n"
	}
	root := writeFiles(t, map[string]string{
		"internal/modules/debrid/webapi/debrid.go":   route("webapi", "HandleGetDebridSettings", "/api/v1/debrid/settings"),
		"internal/modules/playback/webapi/debrid.go": route("webapi", "HandleDebridStartStream", "/api/v1/debrid/stream/start"),
		"internal/modules/library/webapi/debrid.go":  route("webapi", "HandleX", "/api/v1/x"),
	})
	internal := filepath.Join(root, "internal")
	handlers := []*RouteHandler{}
	seen := map[string]string{}
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "modules/debrid/webapi"), &handlers, seen))
	require.NoError(t, generateHandlersFromDir(filepath.Join(internal, "modules/playback/webapi"), &handlers, seen))
	require.Len(t, handlers, 2)
	require.Equal(t, handlers[0].Filename, handlers[1].Filename, "same group: API_ENDPOINTS.DEBRID")
	err := generateHandlersFromDir(filepath.Join(internal, "modules/library/webapi"), &handlers, seen)
	require.Error(t, err, "a third debrid.go is a name clash")
}

func TestCheckTypescriptNamesAreUnique(t *testing.T) {
	require.NoError(t, checkTypescriptNamesAreUnique(map[string]*GoStruct{
		"modules/a/domain.Job": {Package: "modules/a/domain", Name: "Job", FormattedName: "A_Job"},
		"modules/b/domain.Job": {Package: "modules/b/domain", Name: "Job", FormattedName: "B_Job"},
	}))
	err := checkTypescriptNamesAreUnique(map[string]*GoStruct{
		"modules/a/domain.Job": {Package: "modules/a/domain", Name: "Job", FormattedName: "Job"},
		"profiles.Job":         {Package: "profiles", Name: "Job", FormattedName: "Job"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "modules/a/domain.Job and profiles.Job both become the TypeScript type Job")
}

// Self-review regression: a nested slice or map of a module type kept "[]" in the package
// name, so the type lost its module prefix without any error.
func TestGetGoStructsFromFile_NestedModuleTypesKeepTheirPrefix(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/modules/titleindex/domain/job.go": "package domain\n\ntype Job struct{}\n",
		"internal/modules/titleindex/contracts/grid.go": `package contracts

import "seanime/internal/modules/titleindex/domain"

type Grid struct {
	Rows  [][]domain.Job ` + "`json:\"rows\"`" + `
	ByDay map[string][]*domain.Job ` + "`json:\"byDay\"`" + `
}
`,
	})
	s := structsOf(t, filepath.Join(root, "internal/modules/titleindex/contracts/grid.go"))
	require.Equal(t, "Array<Array<TitleIndex_Job>>", s[0].Fields[0].TypescriptType)
	require.Equal(t, "modules/titleindex/domain.Job", s[0].Fields[0].UsedStructType)
	require.Equal(t, "Record<string, Array<TitleIndex_Job>>", s[0].Fields[1].TypescriptType)
	require.Equal(t, "modules/titleindex/domain.Job", s[0].Fields[1].UsedStructType)
}

// A module's handler may name its own package's types with the package name (refactor step S-12:
// the profile endpoints' answers live in their webapi package): they resolve to that package.
func TestGenerateHandlers_ModuleNamesItsOwnPackage(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/modules/titleindex/webapi/answer.go": "package webapi\n\ntype Answer struct {\n\tOK bool `json:\"ok\"`\n}\n\n// HandleAnswer\n//\n//\t@summary answers.\n//\t@route /api/v1/answer [GET]\n//\t@returns webapi.Answer\nfunc (h *Handler) HandleAnswer() error { return nil }\n",
	})
	handlers := []*RouteHandler{}
	require.NoError(t, generateHandlersFromDir(filepath.Join(root, "internal/modules/titleindex/webapi"), &handlers, map[string]string{}))
	require.Len(t, handlers, 1)
	require.Equal(t, "modules/titleindex/webapi.Answer", handlers[0].Api.ReturnGoType)
	require.Equal(t, "TitleIndex_Answer", handlers[0].Api.ReturnTypescriptType)
}

// An import with the package's own name keeps resolving to the import (a parked feature's models
// package embeds the legacy models.BaseModel).
func TestNewFileScope_OwnNameDoesNotHideAnImport(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/parked/report/models/item.go":   "package models\n\nimport \"seanime/internal/database/models\"\n\ntype Item struct {\n\tmodels.BaseModel\n}\n",
		"internal/modules/titleindex/webapi/x.go": "package webapi\n\ntype X struct{}\n",
	})
	for file, want := range map[string]string{
		"internal/parked/report/models/item.go":   "models.BaseModel",
		"internal/modules/titleindex/webapi/x.go": "modules/titleindex/webapi.X",
	} {
		p := filepath.Join(root, file)
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		require.NoError(t, err)
		scope, err := newFileScope(p, f)
		require.NoError(t, err)
		in := map[string]string{"models.BaseModel": "models.BaseModel", "modules/titleindex/webapi.X": "webapi.X"}[want]
		require.Equal(t, want, scope.qualifyTypeString(in), file)
	}
}
