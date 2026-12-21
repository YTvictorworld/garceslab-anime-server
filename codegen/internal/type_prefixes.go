package codegen

import (
	"bufio"
	"fmt"
	"go/ast"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// How codegen names the TypeScript types (see docs/development/codegen.md)
//
// Every exported Go type becomes a TypeScript type named <prefix><TypeName>, e.g.
// anilist.BaseAnime -> AL_BaseAnime. The web interface and the TV app use these names, so they
// must not change when Go code moves to another folder.
//
// The prefix is chosen from the package's import path:
//
//   - Packages under seanime/internal/modules/<module>/... (the new layout) and
//     seanime/internal/parked/<feature>/... (parked features, switched-off skeletons) take the
//     prefix of the longest matching row of moduleTypePrefixes below. Package names there repeat
//     in every module and skeleton (domain, contracts, webapi...), so the package name can't be
//     used. A module or skeleton without a row is an error, never a silent "" prefix.
//   - Every other package keeps the old rule: the prefix comes from its package name in
//     typePrefixesByPackage (generate_structs.go), "" when it isn't listed. This table is frozen:
//     it only shrinks as packages move into internal/modules.

// goModulePath is the module name in go.mod.
const goModulePath = "seanime"

// modulesImportPath is the folder of the new modules (internal/modules/<module>).
const modulesImportPath = goModulePath + "/internal/modules"

// parkedImportPath is the folder of the parked features (internal/parked/<feature>). Their types
// keep the TypeScript names they had before the feature was parked, so the web and the TV app
// still compile.
const parkedImportPath = goModulePath + "/internal/parked"

// layoutRoots are the folders whose packages are named by path, not by package name.
var layoutRoots = []string{modulesImportPath, parkedImportPath}

// typePrefixRule maps an import path prefix to a TypeScript type prefix.
type typePrefixRule struct {
	// ImportPath matches this package and every package below it.
	ImportPath string
	// TSPrefix is put before every type name of the matching packages. When a module takes over a
	// package that already has a prefix, use that same prefix so the generated names don't change.
	TSPrefix string
	// Exact makes the row match only ImportPath itself, not the packages below it: a package
	// added below it later needs its own row instead of silently taking this prefix.
	Exact bool
}

// moduleTypePrefixes has one row per module in internal/modules and per parked feature in
// internal/parked. To add one, add a row with its import path and a prefix no other row uses
// (TestModuleTypePrefixesAreUnique checks it); a parked feature uses the prefix its package had
// before (typePrefixesByPackage), so the generated names don't change. A longer row can give one
// sub-package its own prefix, e.g. a package moved from elsewhere that must keep its old names.
var moduleTypePrefixes = []typePrefixRule{
	// Rows are ready for the first migrations, with the prefixes these packages have today.
	{ImportPath: modulesImportPath + "/episodetags", TSPrefix: "EpisodeTags_"},
	{ImportPath: modulesImportPath + "/titleindex", TSPrefix: "TitleIndex_"},
	{ImportPath: modulesImportPath + "/subtranslate", TSPrefix: "SubTranslate_"},
	{ImportPath: modulesImportPath + "/tvupdates", TSPrefix: "TVUpdates_"},
	// The extension contracts (S-18a) keep the prefixes of internal/extension, its hibike
	// packages and internal/hook_resolver.
	// S-18b: the module's root and webapi have their own exact rows, so a new package of the module
	// needs a row (the whole-module row gave every package the contracts' Extension_ prefix).
	{ImportPath: modulesImportPath + "/extensions", TSPrefix: "Extensions_", Exact: true},
	{ImportPath: modulesImportPath + "/extensions/contracts", TSPrefix: "Extension_"},
	{ImportPath: modulesImportPath + "/extensions/webapi", TSPrefix: "", Exact: true}, // internal/handlers had no prefix
	// The extension repository (S-18b, was internal/extension_repo) keeps ExtensionRepo_.
	{ImportPath: modulesImportPath + "/extensions/application/extensionrepo", TSPrefix: "ExtensionRepo_"},
	// The plugin API (S-18b (b), was internal/plugin, internal/plugin/ui and internal/plugin/prompt).
	// The UI keeps PluginUI_ (package plugin_ui). plugin and prompt had no prefix; their types
	// ("Anime", "Storage", "Manager"...) are internal and none reaches the TypeScript output, so
	// they take Plugin_ and PluginPrompt_ (#298): a same-named type elsewhere can't clash with them.
	{ImportPath: modulesImportPath + "/extensions/application/plugin", TSPrefix: "Plugin_", Exact: true},
	{ImportPath: modulesImportPath + "/extensions/application/plugin/prompt", TSPrefix: "PluginPrompt_", Exact: true},
	{ImportPath: modulesImportPath + "/extensions/application/plugin/ui", TSPrefix: "PluginUI_", Exact: true},
	// The JavaScript runtime (S-18b (c), was internal/goja/goja_runtime and
	// internal/goja/goja_bindings): no prefix, as before (their package names weren't listed).
	{ImportPath: modulesImportPath + "/extensions/application/gojaruntime", TSPrefix: "", Exact: true},
	{ImportPath: modulesImportPath + "/extensions/application/gojabindings", TSPrefix: "", Exact: true},
	// Their shared helpers (S-18b (e), was internal/util/goja): no prefix, as before.
	{ImportPath: modulesImportPath + "/extensions/application/gojautil", TSPrefix: "", Exact: true},
	// The extension bank (S-18b (c), was a struct of the contracts): no TypeScript types.
	{ImportPath: modulesImportPath + "/extensions/application/bank", TSPrefix: "", Exact: true},
	// The module's tables (S-18b (b), plugin_data); no TypeScript types.
	{ImportPath: modulesImportPath + "/extensions/infrastructure/sqlite", TSPrefix: "", Exact: true},
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike", TSPrefix: ""}, // hibikextension had no prefix
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike/manga", TSPrefix: "HibikeManga_"},
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike/onlinestream", TSPrefix: "HibikeOnlinestream_"},
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike/torrent", TSPrefix: "HibikeTorrent_"},
	{ImportPath: modulesImportPath + "/extensions/contracts/hook_resolver", TSPrefix: ""}, // hook_resolver had no prefix
	// The hook manager and its hooks (S-18b (e), was internal/hook, with its test recorder
	// hooktest): no prefix, as before (the package names weren't listed), not Extension_.
	{ImportPath: modulesImportPath + "/extensions/contracts/hook", TSPrefix: ""},
	// The custom source and tracker contracts joined them in S-17b (from internal/extension/hibike).
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike/customsource", TSPrefix: "HibikeCustomSource_"},
	{ImportPath: modulesImportPath + "/extensions/contracts/hibike/tracker", TSPrefix: ""}, // hibiketracker had no prefix
	// The catalog (S-17b). Its contracts keep the prefixes of internal/api/anilist and
	// internal/api/metadata.
	{ImportPath: modulesImportPath + "/catalog", TSPrefix: "Catalog_"},
	{ImportPath: modulesImportPath + "/catalog/contracts/anilist", TSPrefix: "AL_"},
	{ImportPath: modulesImportPath + "/catalog/contracts/metadata", TSPrefix: "Metadata_"},
	{ImportPath: modulesImportPath + "/catalog/contracts/platform", TSPrefix: ""}, // internal/platforms/platform had no prefix
	// The anime model types without local files (auto-select and auto-downloader profiles, S-17b P4)
	// keep the prefix of internal/catalog/anime.
	{ImportPath: modulesImportPath + "/catalog/contracts/anime", TSPrefix: "Anime_"},
	// The catalog's routes (S-19 (b)) keep the names they had in internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/catalog/webapi", TSPrefix: ""},
	// The debrid module (S-13). Its contracts keep the prefix of internal/debrid/debrid; the
	// provider adapters (internal/debrid/torbox, realdebrid, alldebrid, premiumize, dummy) had no
	// prefix and still have none.
	{ImportPath: modulesImportPath + "/debrid", TSPrefix: "Debrid_"},
	{ImportPath: modulesImportPath + "/debrid/infrastructure", TSPrefix: ""},
	// The debrid routes (S-19 (b)) keep the names they had in internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/debrid/webapi", TSPrefix: ""},
	// The library (S-17c). Its continuity contracts keep the prefix of internal/continuity.
	{ImportPath: modulesImportPath + "/library", TSPrefix: "Library_"},
	{ImportPath: modulesImportPath + "/library/contracts/continuity", TSPrefix: "Continuity_"},
	{ImportPath: modulesImportPath + "/library/application/continuity", TSPrefix: "Continuity_"}, // its hook events
	{ImportPath: modulesImportPath + "/library/contracts/history", TSPrefix: ""},                 // internal/profiles/history had no prefix
	// The per-profile lists (S-17d) keep the names of internal/profiles/localplatform, importer
	// and router, which had no prefix: the contract and the adapters that give its types their
	// old names.
	{ImportPath: modulesImportPath + "/library/contracts/lists", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/library/infrastructure/localplatform", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/library/infrastructure/importer", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/library/infrastructure/router", TSPrefix: ""},
	// The library's list routes (S-12) keep the names they had in internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/library/webapi", TSPrefix: ""},
	// The profiles (S-12). internal/profiles, its sub-packages and the profile handlers of
	// internal/handlers had no prefix: the packages with API types keep none.
	{ImportPath: modulesImportPath + "/profiles", TSPrefix: "Profiles_"},
	{ImportPath: modulesImportPath + "/profiles/contracts", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/profiles/application", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/profiles/webapi", TSPrefix: ""},
	// The releases module (S-14). The auto-select, track probe, analyzer and availability packages
	// (internal/torrents/*) had no prefix and keep none; the matching moved from the local scanner
	// keeps Scanner_ (its hook events).
	{ImportPath: modulesImportPath + "/releases", TSPrefix: "Releases_"},
	{ImportPath: modulesImportPath + "/releases/contracts", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/releases/application", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/releases/application/matching", TSPrefix: "Scanner_"},
	// The torrent search and auto-select routes (S-19 (b)) keep the names they had in
	// internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/releases/webapi", TSPrefix: ""},
	// The playback module (S-15). The debrid stream start (internal/debrid/client) and its types,
	// now the module's contract, keep DebridClient_.
	{ImportPath: modulesImportPath + "/playback", TSPrefix: "Playback_"},
	{ImportPath: modulesImportPath + "/playback/contracts", TSPrefix: "DebridClient_"},
	{ImportPath: modulesImportPath + "/playback/application/debridstream", TSPrefix: "DebridClient_"},
	// The players (S-15 (c)) keep the prefixes of internal/directstream, nativeplayer, videocore and
	// mkvparser (internal/mediacore had none); the Matroska types, now the module's contract, keep
	// MKVParser_.
	{ImportPath: modulesImportPath + "/playback/contracts/matroska", TSPrefix: "MKVParser_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/matroska", TSPrefix: "MKVParser_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/directstream", TSPrefix: "Directstream_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/nativeplayer", TSPrefix: "NativePlayer_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/videocore", TSPrefix: "VideoCore_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/mediacore", TSPrefix: ""},
	// S-15 (d): the playlist manager (internal/playlist had no prefix).
	{ImportPath: modulesImportPath + "/playback/application/playlist", TSPrefix: ""},
	// S-15 (d): the transcoder (internal/mediastream) keeps Mediastream_, its media information
	// (videofile) and cassette had none; the media container and the media information are now
	// the module's contract with the same names.
	{ImportPath: modulesImportPath + "/playback/contracts/mediastream", TSPrefix: "Mediastream_"},
	{ImportPath: modulesImportPath + "/playback/contracts/videofile", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/playback/infrastructure/transcoder", TSPrefix: "Mediastream_"},
	{ImportPath: modulesImportPath + "/playback/infrastructure/transcoder/cassette", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/playback/infrastructure/transcoder/videofile", TSPrefix: ""},
	// The system module (S-19 (b)): the status, the logs, the app updates, the docs, the event
	// websocket and the video proxy keep the names they had in internal/handlers (no prefix); the
	// features that can be switched off keep the prefix of internal/core.
	{ImportPath: modulesImportPath + "/system", TSPrefix: "System_"},
	{ImportPath: modulesImportPath + "/system/webapi", TSPrefix: ""},
	{ImportPath: modulesImportPath + "/system/contracts/features", TSPrefix: "INTERNAL_", Exact: true},
	// The security module (S-19 (b)): the request checks and the AniList login routes keep the
	// names they had in internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/security", TSPrefix: "Security_"},
	{ImportPath: modulesImportPath + "/security/webapi", TSPrefix: ""},
	// The settings module (S-19 (b)): the settings and theme routes keep the names they had in
	// internal/handlers (no prefix).
	{ImportPath: modulesImportPath + "/settings", TSPrefix: "Settings_"},
	{ImportPath: modulesImportPath + "/settings/webapi", TSPrefix: ""},
	// Parked features keep the prefix of their old package (S-16).
	{ImportPath: parkedImportPath + "/discord", TSPrefix: "DiscordRPC_"}, // discordrpc_presence, discordrpc_client
	{ImportPath: parkedImportPath + "/report", TSPrefix: "Report_"},
	{ImportPath: parkedImportPath + "/libraryexplorer", TSPrefix: "LibraryExplorer_"}, // library_explorer
	{ImportPath: parkedImportPath + "/extensionplayground", TSPrefix: ""},             // extension_playground had no prefix
	{ImportPath: parkedImportPath + "/offline", TSPrefix: "Local_"},                   // local
	{ImportPath: parkedImportPath + "/onlinestream", TSPrefix: "Onlinestream_"},
	{ImportPath: parkedImportPath + "/manga", TSPrefix: "Manga_"},
	{ImportPath: parkedImportPath + "/manga/models", TSPrefix: "Models_"},                          // database/models
	{ImportPath: parkedImportPath + "/manga/contracts/downloader", TSPrefix: "ChapterDownloader_"}, // chapter_downloader
	{ImportPath: parkedImportPath + "/torrentclients", TSPrefix: "TorrentClient_"},                 // torrent_client
	{ImportPath: parkedImportPath + "/autodownloader", TSPrefix: "AutoDownloader_"},
	{ImportPath: parkedImportPath + "/autodownloader/models", TSPrefix: "Models_"}, // database/models
	// The desktop media players (S-16c): internal/mediaplayers/mediaplayer had no prefix; the
	// desktop playback manager's hook events keep PlaybackManager_.
	{ImportPath: parkedImportPath + "/mediaplayers", TSPrefix: ""},
	{ImportPath: parkedImportPath + "/mediaplayers/contracts/playbackmanager", TSPrefix: "PlaybackManager_"},
	// The local library scanner (S-16b): internal/library/scanner had Scanner_, its scan
	// summaries Summary_ (internal/library/summary) and its tables Models_.
	{ImportPath: parkedImportPath + "/scanner", TSPrefix: "Scanner_"},
	{ImportPath: parkedImportPath + "/scanner/contracts/summary", TSPrefix: "Summary_"},
	{ImportPath: parkedImportPath + "/scanner/models", TSPrefix: "Models_"},
	{ImportPath: parkedImportPath + "/scanner/webapi", TSPrefix: ""}, // internal/handlers had no prefix
	// The desktop app's mpv core and Nakama (S-16c (b)) keep the prefixes of internal/mpvcore and
	// internal/nakama.
	{ImportPath: parkedImportPath + "/mpvcore", TSPrefix: "MpvCore_"},
	{ImportPath: parkedImportPath + "/nakama", TSPrefix: "Nakama_"},
}

// isModuleImportPath reports whether the package is inside internal/modules/<module> or
// internal/parked/<feature>: the folders whose packages are named by path.
func isModuleImportPath(importPath string) bool {
	return layoutRoot(importPath) != ""
}

// layoutRoot returns the element of layoutRoots that importPath is under, or "".
func layoutRoot(importPath string) string {
	for _, root := range layoutRoots {
		if strings.HasPrefix(importPath, root+"/") {
			return root
		}
	}
	return ""
}

// tsPrefixForPackage returns the TypeScript prefix of the types of the package at importPath,
// whose package clause is pkgName.
func tsPrefixForPackage(importPath string, pkgName string) (string, error) {
	if !isModuleImportPath(importPath) {
		return typePrefixesByPackage[pkgName], nil
	}
	if strings.Contains(importPath, ".") {
		// Type references are written "package.Type"; a dot in the path would split them wrong.
		return "", fmt.Errorf("codegen: package %q: folders under internal/modules and internal/parked can't contain a dot", importPath)
	}
	best := -1
	for i, rule := range moduleTypePrefixes {
		if importPath != rule.ImportPath && (rule.Exact || !strings.HasPrefix(importPath, rule.ImportPath+"/")) {
			continue
		}
		if best == -1 || len(rule.ImportPath) > len(moduleTypePrefixes[best].ImportPath) {
			best = i
		}
	}
	if best == -1 {
		root := layoutRoot(importPath)
		module := strings.SplitN(strings.TrimPrefix(importPath, root+"/"), "/", 2)[0]
		return "", fmt.Errorf("codegen: no TypeScript type prefix for package %q: add a row for %q to moduleTypePrefixes in codegen/internal/type_prefixes.go (see docs/development/codegen.md)",
			importPath, root+"/"+module)
	}
	return moduleTypePrefixes[best].TSPrefix, nil
}

// packageKey is how codegen names a package in its JSON files ("package" and "pkg.Type"
// references). It must be unique per package: outside internal/modules it is the package name,
// as before; inside it (or inside internal/parked) is the path below internal/ (e.g.
// "modules/episodetags/domain", "parked/report/contracts"), which can't clash with a package
// name because it has a slash.
func packageKey(importPath string, pkgName string) string {
	if isModuleImportPath(importPath) {
		return strings.TrimPrefix(importPath, goModulePath+"/internal/")
	}
	return pkgName
}

// getTypePrefix returns the TypeScript prefix for a package key (see packageKey).
func getTypePrefix(key string) string {
	if isLayoutKey(key) {
		prefix, err := tsPrefixForPackage(goModulePath+"/internal/"+key, path.Base(key))
		if err != nil {
			// Keys of module packages are only made by newFileScope, which checks the path first.
			panic(err)
		}
		return prefix
	}
	return typePrefixesByPackage[key]
}

// fileScope resolves the package names written in one Go file to package keys.
type fileScope struct {
	// key is the package key of the file's own package.
	key string
	// moduleImports maps the name a file uses for an imported internal/modules package to its
	// key. Other imports aren't listed: they keep resolving by their name, as before.
	moduleImports map[string]string
}

// legacyScope is the scope used where no file is known: the package name is the key.
func legacyScope(pkgName string) *fileScope {
	return &fileScope{key: pkgName}
}

// newFileScope builds the scope of a parsed Go file at filePath. It fails when the file's
// package or one of its imports is in a module without a prefix row.
func newFileScope(filePath string, file *ast.File) (*fileScope, error) {
	importPath, err := importPathOfDir(filepath.Dir(filePath))
	if err != nil {
		return nil, err
	}
	pkgName := file.Name.Name
	if _, err := tsPrefixForPackage(importPath, pkgName); err != nil {
		return nil, fmt.Errorf("%s: %w", filePath, err)
	}
	scope := &fileScope{key: packageKey(importPath, pkgName)}
	importNames := map[string]bool{}
	for _, imp := range file.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if imp.Name != nil {
			importNames[imp.Name.Name] = true
		} else {
			importNames[path.Base(impPath)] = true
		}
		if !isModuleImportPath(impPath) {
			continue
		}
		name := path.Base(impPath) // the layout's package names match their folder names
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		if _, err := tsPrefixForPackage(impPath, path.Base(impPath)); err != nil {
			return nil, fmt.Errorf("%s: %w", filePath, err)
		}
		if scope.moduleImports == nil {
			scope.moduleImports = make(map[string]string)
		}
		scope.moduleImports[name] = packageKey(impPath, path.Base(impPath))
	}
	// A module file may name its own package's types with the package name ("webapi.X" in a
	// handler's @returns, refactor step S-12), unless an import already uses that name (e.g. a
	// parked feature's models package that embeds the legacy models.BaseModel).
	if isModuleImportPath(importPath) {
		if !importNames[pkgName] {
			if scope.moduleImports == nil {
				scope.moduleImports = make(map[string]string)
			}
			scope.moduleImports[pkgName] = scope.key
		}
	}
	return scope, nil
}

// resolve turns the package name written before a dot ("contracts" in contracts.Job) into a
// package key. Names that aren't internal/modules imports are returned as they are.
func (s *fileScope) resolve(name string) string {
	if key, ok := s.moduleImports[name]; ok {
		return key
	}
	return name
}

// usedStructType returns the "pkgKey.Type" a type expression refers to, and the package key.
// e.g. []*models.User -> "models.User", "models"; User in package anime -> "anime.User", "anime".
func (s *fileScope) usedStructType(expr ast.Expr) (string, string) {
	usedStructType := fieldTypeToUsedStructType(expr)

	switch usedStructType {
	case "string", "bool", "byte", "uint", "uint8", "uint16", "uint32", "uint64", "int", "int8", "int16", "int32", "int64", "float", "float32", "float64":
		return "", ""
	case "__STRUCT__":
		return "", ""
	}

	if usedStructType != "" && !strings.Contains(usedStructType, ".") {
		usedStructType = s.key + "." + usedStructType
	} else if i := strings.Index(usedStructType, "."); i >= 0 {
		// Nested types keep a "[]" or "map[K]" before the package name ([][]domain.Job ->
		// "[]domain.Job"). For packages outside internal/modules that stays as before; for a
		// module it is dropped, so the type gets its module's prefix and can be looked up.
		qualifier := usedStructType[:i]
		name := qualifier[strings.LastIndexAny(qualifier, "[]*")+1:]
		if key, ok := s.moduleImports[name]; ok {
			return key + usedStructType[i:], key
		}
	}

	// Package keys have no dots (tsPrefixForPackage refuses them), so this is the whole key.
	pkgName := strings.Split(usedStructType, ".")[0]

	return usedStructType, pkgName
}

var qualifiedNameRe = regexp.MustCompile(`(^|[^A-Za-z0-9_])([A-Za-z_][A-Za-z0-9_]*)\.`)

// qualifyTypeString rewrites the package names of a written Go type ("[]contracts.Job", from an
// @returns comment) into package keys. Without internal/modules imports it changes nothing.
func (s *fileScope) qualifyTypeString(goType string) string {
	if len(s.moduleImports) == 0 {
		return goType
	}
	return qualifiedNameRe.ReplaceAllStringFunc(goType, func(m string) string {
		sub := qualifiedNameRe.FindStringSubmatch(m)
		return sub[1] + s.resolve(sub[2]) + "."
	})
}

// importPathCache maps an absolute directory to its Go import path.
var importPathCache = map[string]string{}

// importPathOfDir returns the Go import path of the package in dir, from the nearest go.mod.
func importPathOfDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if p, ok := importPathCache[abs]; ok {
		return p, nil
	}
	for root := abs; ; {
		modulePath, err := readModulePath(filepath.Join(root, "go.mod"))
		if err == nil {
			rel, err := filepath.Rel(root, abs)
			if err != nil {
				return "", err
			}
			p := path.Join(modulePath, filepath.ToSlash(rel))
			importPathCache[abs] = p
			return p, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(root)
		if parent == root {
			return "", fmt.Errorf("codegen: no go.mod above %s", abs)
		}
		root = parent
	}
}

func readModulePath(goModPath string) (string, error) {
	f, err := os.Open(goModPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("codegen: no module line in %s", goModPath)
}

// isLayoutKey reports whether a package key names a package of internal/modules or
// internal/parked (see packageKey).
func isLayoutKey(key string) bool {
	return strings.HasPrefix(key, "modules/") || strings.HasPrefix(key, "parked/")
}

// HandlerDirs returns the folders with route handlers: every internalDir/modules/<module>/webapi
// and every internalDir/parked/<feature>/webapi, in a stable order, after internalDir/handlers if
// it exists (the legacy route handlers; refactor step S-19 (b) emptied and deleted it, so the
// server's tree has none). Missing folders are fine.
func HandlerDirs(internalDir string) []string {
	var dirs []string
	if info, err := os.Stat(filepath.Join(internalDir, "handlers")); err == nil && info.IsDir() {
		dirs = append(dirs, filepath.Join(internalDir, "handlers"))
	}
	for _, root := range []string{"modules", "parked"} {
		webapis, _ := filepath.Glob(filepath.Join(internalDir, root, "*", "webapi"))
		for _, dir := range webapis { // Glob returns them sorted
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}
