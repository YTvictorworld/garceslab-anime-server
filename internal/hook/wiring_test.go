package hook_test

// Garceslab Anime (refactor step S-18b (d)): the server passes its hook manager to every place
// that triggers a hook. Code built without one falls back to the deprecated global
// (hook.OrLegacyGlobal), which only tests may rely on, so nothing would notice server code that
// forgets to pass it: its hooks would silently stop reaching plugins. This test reads the
// server's source (not the tests) and fails when an options struct or struct with a HookManager
// field is built without it, when a function that takes the manager is given a literal nil, or
// when the platform constructor without a manager is used.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// hookParams are the functions that take the hook manager as a positional argument, with its
// index.
var hookParams = map[string]int{
	"NewPlatformHelper":           0,
	"NewAnilistPlatformWithHooks": 0,
	"GetScheduleItems":            0,
	"ListMissedSequels":           0,
	"FetchAniZipMedia":            0,
	"FetchAniZipMediaC":           0,
	"FetchAnimapMedia":            0,
	"newProfilesRuntime":          0,
	"NewContinuity":               3,
	"newContinuity":               3,
	"NewProfileLists":             6,
	"NewProfilesRuntime":          7,
}

type sourceFile struct {
	path string // relative to the module root
	dir  string // import path of its package
	file *ast.File
}

func TestServerCodeAlwaysPassesTheHookManager(t *testing.T) {
	root := moduleRoot(t)
	files := parseServerSources(t, root)

	// Pass 1: package names, and the struct types with a HookManager field.
	pkgNames := map[string]string{} // import path -> package name
	withHooks := map[string]bool{}  // "importpath.Type"
	for _, f := range files {
		pkgNames[f.dir] = f.file.Name.Name
		ast.Inspect(f.file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					if name.Name == "HookManager" {
						withHooks[f.dir+"."+ts.Name.Name] = true
					}
				}
			}
			return true
		})
	}
	if len(withHooks) < 10 {
		t.Fatalf("found only %d structs with a HookManager field; is the source walk broken?", len(withHooks))
	}

	// Pass 2: the literals of those types and the calls.
	var problems []string
	for _, f := range files {
		imports := map[string]string{} // name in this file -> import path
		for _, imp := range f.file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			name := ""
			if imp.Name != nil {
				name = imp.Name.Name
			} else if n, ok := pkgNames[path]; ok {
				name = n
			} else {
				name = path[strings.LastIndex(path, "/")+1:]
			}
			imports[name] = path
		}
		typeKey := func(expr ast.Expr) string {
			switch e := expr.(type) {
			case *ast.Ident:
				return f.dir + "." + e.Name
			case *ast.SelectorExpr:
				if x, ok := e.X.(*ast.Ident); ok {
					if path, ok := imports[x.Name]; ok {
						return path + "." + e.Sel.Name
					}
				}
			}
			return ""
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				// The constructor without a manager is the fallback itself.
				return n.Name.Name != "NewAnilistPlatform"
			case *ast.CompositeLit:
				key := typeKey(n.Type)
				if key == "" || !withHooks[key] {
					return true
				}
				set := false
				for _, elt := range n.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						set = true // positional literal: every field is given
						break
					}
					if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "HookManager" {
						if v, ok := kv.Value.(*ast.Ident); !ok || v.Name != "nil" {
							set = true
						}
					}
				}
				if !set {
					problems = append(problems, f.position(n.Pos())+": "+key+" literal without HookManager")
				}
			case *ast.CallExpr:
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if name == "NewAnilistPlatform" {
					problems = append(problems, f.position(n.Pos())+": NewAnilistPlatform builds the platform without the hook manager; use NewAnilistPlatformWithHooks")
				}
				if idx, ok := hookParams[name]; ok && idx < len(n.Args) {
					if v, ok := n.Args[idx].(*ast.Ident); ok && v.Name == "nil" {
						problems = append(problems, f.position(n.Pos())+": "+name+" is given a nil hook manager")
					}
				}
			}
			return true
		})
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

var fset = token.NewFileSet()

func (f sourceFile) position(pos token.Pos) string {
	p := fset.Position(pos)
	return f.path + ":" + strconv.Itoa(p.Line)
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

// parseServerSources parses the non-test Go files of internal/ and mobile/ (without the test
// helpers, the files that import "testing").
func parseServerSources(t *testing.T, root string) []sourceFile {
	t.Helper()
	var files []sourceFile
	for _, top := range []string{"internal", "mobile"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				if imp.Path.Value == `"testing"` {
					return nil // a test helper (NewTestProvider, NewTestManager…)
				}
			}
			rel, _ := filepath.Rel(root, path)
			files = append(files, sourceFile{path: filepath.ToSlash(rel), dir: "seanime/" + filepath.ToSlash(filepath.Dir(rel)), file: file})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}
