package archtest

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// modulePath is the Go module path in go.mod. It never changes in the refactor (PLAN §4.4).
const modulePath = "seanime"

// pkg is one folder of Go files of the repository.
type pkg struct {
	dir   string // folder relative to the repository root, with slashes ("." for the root)
	where location
	files []*goFile // every .go file of the folder, tests included
	// readme is true when the folder has a README.md (checked for parked features).
	readme bool
}

// goFile is one parsed .go file.
type goFile struct {
	path    string // relative to the repository root, with slashes
	test    bool   // *_test.go
	fset    *token.FileSet
	ast     *ast.File // full syntax for files under internal/modules, imports only elsewhere
	imports []string
}

// importPath is the package's Go import path.
func (p *pkg) importPath() string {
	if p.dir == "." {
		return modulePath
	}
	return modulePath + "/" + p.dir
}

// loadRepo reads every Go package under root, which must hold the go.mod of module "seanime".
// It skips folders the go tool ignores (testdata, names starting with "." or "_"), node_modules
// and nested Go modules, and files marked "//go:build ignore".
func loadRepo(root string) ([]*pkg, error) {
	if err := checkGoMod(root); err != nil {
		return nil, err
	}
	byDir := map[string]*pkg{}
	readmes := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			name := d.Name()
			if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir // another Go module
			}
			return nil
		}
		if d.Name() == "README.md" {
			readmes[pathDir(rel)] = true
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		dir := pathDir(rel)
		f, err := parseGoFile(path, rel, strings.HasPrefix(dir+"/", "internal/modules/"))
		if err != nil {
			return err
		}
		if f == nil {
			return nil // //go:build ignore
		}
		p := byDir[dir]
		if p == nil {
			p = &pkg{dir: dir, where: locate(dir)}
			byDir[dir] = p
		}
		p.files = append(p.files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	pkgs := make([]*pkg, 0, len(byDir))
	for _, p := range byDir {
		p.readme = readmes[p.dir]
		pkgs = append(pkgs, p)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].dir < pkgs[j].dir })
	return pkgs, nil
}

func checkGoMod(root string) error {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return fmt.Errorf("archtest: no go.mod in %s: %w", root, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			if fields[1] != modulePath {
				return fmt.Errorf("archtest: go.mod in %s is module %q, want %q", root, fields[1], modulePath)
			}
			return nil
		}
	}
	return fmt.Errorf("archtest: go.mod in %s has no module line", root)
}

// parseGoFile parses one file: the whole syntax when full is set, otherwise only the imports.
// It returns nil for a file with a "//go:build ignore" line (generators and scripts that are
// never part of a build).
func parseGoFile(path, rel string, full bool) (*goFile, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if buildIgnored(src) {
		return nil, nil
	}
	mode := parser.ParseComments | parser.SkipObjectResolution
	if !full {
		mode |= parser.ImportsOnly
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, mode)
	if err != nil {
		return nil, fmt.Errorf("archtest: %w", err)
	}
	f := &goFile{
		path: rel,
		test: strings.HasSuffix(rel, "_test.go"),
		fset: fset,
		ast:  file,
	}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("archtest: %s: bad import %s", rel, imp.Path.Value)
		}
		f.imports = append(f.imports, p)
	}
	return f, nil
}

// buildIgnored reports whether the file header (before the package clause) has
// "//go:build ignore".
func buildIgnored(src []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if line == "//go:build ignore" {
			return true
		}
	}
	return false
}

func pathDir(rel string) string {
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return "."
	}
	return rel[:i]
}
