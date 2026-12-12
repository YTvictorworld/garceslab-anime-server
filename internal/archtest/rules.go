package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The rules, by the id used in messages and in legacy_allowlist.txt. PLAN §7.1 and
// docs/architecture/archtest.md explain each one.
const (
	ruleDomain      = "domain-imports"
	ruleContracts   = "contracts-imports"
	ruleApplication = "application-imports"
	ruleWebapi      = "webapi-imports"
	ruleCrossModule = "cross-module"
	ruleModuleRoot  = "module-root"
	ruleParked      = "parked"
	ruleCore        = "core"
	ruleShared      = "shared-imports"
	ruleGorm        = "gorm"
	ruleGormTypes   = "gorm-types"
	ruleSQLTables   = "sql-tables"
	ruleGlobals     = "globals"
)

var allRules = []string{
	ruleDomain, ruleContracts, ruleApplication, ruleWebapi, ruleCrossModule, ruleModuleRoot,
	ruleParked, ruleCore, ruleShared, ruleGorm, ruleGormTypes, ruleSQLTables, ruleGlobals,
}

// violation is one broken rule. where and what make its key in legacy_allowlist.txt:
// for import rules, the importing folder and the imported path; for the others, the file and
// what in it (a variable, a table, a struct field).
type violation struct {
	rule  string
	where string
	what  string
	file  string // where to look (the first file with the import, or the file itself)
	why   string
}

func (v violation) key() string { return v.rule + " " + v.where + " " + v.what }

func (v violation) String() string {
	return fmt.Sprintf("[%s] %s: %s", v.rule, v.file, v.why)
}

// area is the part of the tree a folder belongs to.
type area int

const (
	areaOther  area = iota // legacy code (internal/handlers, internal/database, main.go, …)
	areaModule             // internal/modules/<m>/…
	areaHost               // internal/host/…
	areaShared             // internal/shared/…
	areaParked             // internal/parked/…
	areaCore               // internal/core/…
)

// location says where a folder sits in the target tree.
type location struct {
	area area
	// name is the module (areaModule), the parked feature (areaParked) or the shared package
	// (areaShared, e.g. "sqlitex").
	name string
	// layer is, for a module, "" for its root (module.go) or the first folder below it
	// ("domain", "contracts", "application", "infrastructure", "webapi", or another folder);
	// for a parked feature, the first folder below it ("models", …).
	layer string
}

// locate classifies a folder relative to the repository root ("internal/modules/x/domain").
func locate(dir string) location {
	parts := strings.Split(dir, "/")
	if len(parts) < 2 || parts[0] != "internal" {
		return location{area: areaOther}
	}
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	switch parts[1] {
	case "modules":
		if len(parts) < 3 {
			return location{area: areaOther}
		}
		return location{area: areaModule, name: parts[2], layer: at(3)}
	case "host":
		return location{area: areaHost}
	case "shared":
		return location{area: areaShared, name: at(2)}
	case "parked":
		return location{area: areaParked, name: at(2), layer: at(3)}
	case "core":
		return location{area: areaCore}
	}
	return location{area: areaOther}
}

// locateImport classifies an import path; ok is false outside module "seanime".
func locateImport(path string) (where location, dir string, ok bool) {
	if path == modulePath {
		return location{area: areaOther}, ".", true
	}
	if !strings.HasPrefix(path, modulePath+"/") {
		return location{}, "", false
	}
	dir = strings.TrimPrefix(path, modulePath+"/")
	return locate(dir), dir, true
}

// isStdlib reports whether path is a standard library package: no dot in its first element.
func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".") && path != modulePath && !strings.HasPrefix(path, modulePath+"/")
}

// domainIO lists standard library packages that do I/O: domain rules must be testable without
// network or disk (PLAN §4.3), so domain doesn't import them. net/url and net/netip only
// parse values.
func domainIO(path string) bool {
	switch {
	case path == "net/url" || path == "net/netip":
		return false
	case path == "net" || strings.HasPrefix(path, "net/"),
		path == "os" || strings.HasPrefix(path, "os/"),
		strings.HasPrefix(path, "database/"),
		path == "syscall":
		return true
	}
	return false
}

func isGorm(path string) bool {
	return path == "gorm.io" || strings.HasPrefix(path, "gorm.io/") ||
		path == "github.com/glebarez/sqlite" || strings.HasPrefix(path, "github.com/glebarez/sqlite/")
}

func isEcho(path string) bool {
	return strings.HasPrefix(path, "github.com/labstack/echo")
}

// check runs every rule over the packages. owners maps a table name to the modules that own it
// (table_owners.txt).
func check(pkgs []*pkg, owners map[string][]string) []violation {
	var violations []violation
	violations = append(violations, checkParkedRoots(pkgs)...)
	for _, p := range pkgs {
		violations = append(violations, checkImports(p)...)
		violations = append(violations, checkParkedLayout(p)...)
		if p.where.area == areaModule {
			for _, f := range p.files {
				if f.test {
					continue
				}
				violations = append(violations, checkGormTags(p, f)...)
				violations = append(violations, checkSQLTables(p, f, owners)...)
				violations = append(violations, checkGlobals(f)...)
			}
		}
	}
	sort.SliceStable(violations, func(i, j int) bool { return violations[i].key() < violations[j].key() })
	return violations
}

// parkedLayers are the only folders a parked feature has besides its root (module.go and
// README.md): see docs/architecture/overview.md, "Parking a feature".
var parkedLayers = []string{"contracts", "webapi", "models"}

// checkParkedLayout: a parked feature is internal/parked/<x>/ with module.go and README.md, and
// only the folders of parkedLayers, one level deep (contracts/ may have sub-packages, as a
// module's contracts may: a type that must keep an old TypeScript prefix needs its own package). It runs once per folder of Go code under
// internal/parked.
func checkParkedLayout(p *pkg) []violation {
	if p.where.area != areaParked {
		return nil
	}
	v := violation{rule: ruleParked, where: p.dir, file: p.dir}
	depth := strings.Count(p.dir, "/") // internal/parked/<x> is 2
	switch {
	case p.where.name == "":
		v.what, v.why = "layout", "Go code directly in internal/parked; each parked feature has its own folder internal/parked/<feature>"
	case (depth > 3 && p.where.layer != "contracts") || (p.where.layer != "" && !contains(parkedLayers, p.where.layer)):
		v.what, v.why = "layout", fmt.Sprintf("%s is not a folder of a parked feature; a skeleton has only module.go, README.md, %s", p.dir, strings.Join(parkedLayers, "/, ")+"/")
	case p.where.layer == "" && !p.readme:
		v.what, v.why = "README.md", fmt.Sprintf("%s has no README.md; a parked feature says what it did, its TODO list and where the old code is (tag before-parking)", p.dir)
	default:
		return nil
	}
	return []violation{v}
}

// checkParkedRoots: every parked feature with Go code has a root package (module.go, the
// switched-off implementation that host wires).
func checkParkedRoots(pkgs []*pkg) []violation {
	roots := map[string]bool{}
	features := map[string]string{}
	for _, p := range pkgs {
		if p.where.area != areaParked || p.where.name == "" {
			continue
		}
		if p.where.layer == "" {
			roots[p.where.name] = true
		} else if _, seen := features[p.where.name]; !seen {
			features[p.where.name] = p.dir
		}
	}
	var out []violation
	for name, dir := range features {
		if roots[name] {
			continue
		}
		root := "internal/parked/" + name
		out = append(out, violation{rule: ruleParked, where: root, what: "module.go", file: dir,
			why: fmt.Sprintf("%s has no module.go; a parked feature's root holds the switched-off implementation that internal/host wires", root)})
	}
	return out
}

// checkImports applies the import rules to the non-test files of one folder.
func checkImports(p *pkg) []violation {
	firstFile := map[string]string{}
	var imports []string
	for _, f := range p.files {
		if f.test {
			continue
		}
		for _, imp := range f.imports {
			if _, seen := firstFile[imp]; !seen {
				firstFile[imp] = f.path
				imports = append(imports, imp)
			}
		}
	}
	sort.Strings(imports)

	var out []violation
	for _, imp := range imports {
		for _, v := range importViolations(p.dir, p.where, imp) {
			v.where = p.dir
			v.file = firstFile[imp]
			out = append(out, v)
		}
	}
	return out
}

// importViolations returns the rules broken by folder dir (at a) importing path imp.
func importViolations(dir string, a location, imp string) []violation {
	var out []violation
	add := func(rule, what, why string) {
		out = append(out, violation{rule: rule, what: what, why: why})
	}
	b, bdir, internal := locateImport(imp)
	what := imp
	if internal {
		what = bdir
	}
	sameModule := internal && a.area == areaModule && b.area == areaModule && a.name == b.name

	// Layers inside a module.
	if a.area == areaModule {
		switch a.layer {
		case "domain":
			if !(isStdlib(imp) && !domainIO(imp)) && !(sameModule && b.layer == "domain") {
				add(ruleDomain, what, fmt.Sprintf("modules/%s/domain imports %q; domain only imports the standard library (no network, disk or database) and its own domain", a.name, imp))
			}
		case "contracts":
			// Allowed: the standard library, third-party packages except the HTTP framework
			// (GORM has its own rule), its own domain and contracts, and other modules' contracts.
			ownOrContracts := sameModule && (b.layer == "domain" || b.layer == "contracts") ||
				b.area == areaModule && b.layer == "contracts"
			if isEcho(imp) || (internal && !ownOrContracts) {
				add(ruleContracts, what, fmt.Sprintf("modules/%s/contracts imports %q; contracts imports the standard library, third-party packages (not Echo or GORM), its own domain and other modules' contracts", a.name, imp))
			}
		case "application":
			switch {
			case sameModule && (b.layer == "infrastructure" || b.layer == "webapi"):
				add(ruleApplication, what, fmt.Sprintf("modules/%s/application imports its own %s; declare a port in application (ports.go) and let infrastructure implement it", a.name, b.layer))
			case isEcho(imp) || isGorm(imp):
				add(ruleApplication, what, fmt.Sprintf("modules/%s/application imports %q; use cases know neither HTTP (Echo) nor the database (GORM)", a.name, imp))
			}
		case "webapi":
			if sameModule && b.layer == "infrastructure" {
				add(ruleWebapi, what, fmt.Sprintf("modules/%s/webapi imports its own infrastructure; handlers call the use cases (application or contracts)", a.name))
			}
		}
	}

	// Between modules, and from outside into a module.
	if internal && b.area == areaModule {
		switch {
		case b.layer == "" && a.area != areaHost:
			add(ruleModuleRoot, what, fmt.Sprintf("%s imports the root of module %s (module.go); only internal/host wires modules, others import %s/contracts", dir, b.name, bdir))
		case b.layer != "" && b.layer != "contracts" && !sameModule:
			why := fmt.Sprintf("%s imports %s; from another module (or from outside) only modules/%s/contracts may be imported", dir, bdir, b.name)
			if b.layer == "infrastructure" {
				why += fmt.Sprintf("; its tables and models belong to %s: ask it through its contracts", b.name)
			}
			add(ruleCrossModule, what, why)
		}
	}

	if internal && b.area == areaParked {
		sameFeature := a.area == areaParked && a.name == b.name
		switch {
		case sameFeature:
			// A skeleton's own folders use each other (module.go builds webapi, …).
		case a.area == areaHost:
			if b.layer != "" && b.layer != "models" {
				add(ruleParked, what, fmt.Sprintf("internal/host imports %s; host imports only a parked feature's root (module.go) and its models", bdir))
			}
		case a.area == areaParked:
			add(ruleParked, what, fmt.Sprintf("%s imports %s; a parked feature doesn't use another parked feature", dir, bdir))
		default:
			add(ruleParked, what, fmt.Sprintf("%s imports parked code %s; only internal/host may (it mounts the skeleton's routes and registers its models, PLAN §6)", dir, bdir))
		}
	}
	if internal && b.area == areaCore && a.area != areaCore && a.area != areaHost {
		add(ruleCore, what, fmt.Sprintf("%s imports internal/core; new code takes its dependencies from internal/host instead of *core.App", dir))
	}
	if internal && a.area == areaShared && b.area == areaModule {
		add(ruleShared, what, fmt.Sprintf("internal/shared/%s imports %s; shared code knows no module", a.name, bdir))
	}
	if isGorm(imp) {
		allowed := (a.area == areaModule && a.layer == "infrastructure") ||
			(a.area == areaShared && a.name == "sqlitex") ||
			(a.area == areaParked && a.layer == "models")
		if !allowed {
			add(ruleGorm, what, fmt.Sprintf("%s imports %q; the database is used only in modules/<m>/infrastructure, internal/shared/sqlitex and internal/parked/<x>/models", dir, imp))
		}
	}
	return out
}

// checkGormTags: application and contracts don't expose GORM models (fields tagged `gorm:"…"`).
func checkGormTags(p *pkg, f *goFile) []violation {
	if p.where.layer != "application" && p.where.layer != "contracts" {
		return nil
	}
	var out []violation
	ast.Inspect(f.ast, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		tag, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			return true
		}
		if _, ok := reflect.StructTag(tag).Lookup("gorm"); !ok {
			return true
		}
		name := exprString(field.Type)
		if len(field.Names) > 0 {
			name = field.Names[0].Name
		}
		out = append(out, violation{
			rule: ruleGormTypes, where: f.path, what: name, file: position(f, field.Pos()),
			why: fmt.Sprintf("field %s has a gorm tag in modules/%s/%s; GORM models live in infrastructure, ports and contracts use plain structs", name, p.where.name, p.where.layer),
		})
		return true
	})
	return out
}

// sqlTableRef finds table names after FROM, INTO, UPDATE, JOIN and TABLE (upper case, as SQL is
// written in this code base; lower-case words are usually prose in log messages). It skips
// "OR IGNORE"-style conflict clauses, "IF [NOT] EXISTS", a schema name ("main.") and quotes.
var sqlTableRef = regexp.MustCompile(
	`\b(?:FROM|INTO|UPDATE|JOIN|TABLE)\s+` +
		`(?:OR\s+(?:ABORT|FAIL|IGNORE|REPLACE|ROLLBACK)\s+)?` +
		`(?:IF\s+(?:NOT\s+)?EXISTS\s+)?` +
		"(?:[`\"\\[]?[A-Za-z_][A-Za-z0-9_]*[`\"\\]]?\\.)?" +
		"[`\"\\[]?([A-Za-z_][A-Za-z0-9_]*)")

// checkSQLTables (best effort): SQL strings in modules/X don't name tables of another owner.
// It sees string literals only, not SQL built from pieces; the import rules cover GORM models.
func checkSQLTables(p *pkg, f *goFile, owners map[string][]string) []violation {
	var out []violation
	seen := map[string]bool{}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, m := range sqlTableRef.FindAllStringSubmatch(s, -1) {
			table := m[1]
			own, known := owners[table]
			if !known || seen[table] || contains(own, p.where.name) {
				continue
			}
			seen[table] = true
			out = append(out, violation{
				rule: ruleSQLTables, where: f.path, what: table, file: position(f, lit.Pos()),
				why: fmt.Sprintf("SQL in module %s names table %q, which belongs to %s (table_owners.txt); ask its owner through its contracts", p.where.name, table, strings.Join(own, ", ")),
			})
		}
		return true
	})
	return out
}

var errVarName = regexp.MustCompile(`^[Ee]rr([A-Z0-9_]|$)`)

// checkGlobals: no package-level variables in modules (state goes in structs built by
// module.go). Allowed: "_" (interface checks), sentinel errors (Err…, err…) and //go:embed.
func checkGlobals(f *goFile) []violation {
	var out []violation
	for _, decl := range f.ast.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if hasEmbed(gen.Doc) || hasEmbed(vs.Doc) {
				continue
			}
			for _, name := range vs.Names {
				if name.Name == "_" || errVarName.MatchString(name.Name) {
					continue
				}
				out = append(out, violation{
					rule: ruleGlobals, where: f.path, what: name.Name, file: position(f, name.Pos()),
					why: fmt.Sprintf("package-level variable %s; keep state in a struct that module.go builds (constants, sentinel errors and _ checks are fine)", name.Name),
				})
			}
		}
	}
	return out
}

func hasEmbed(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if strings.HasPrefix(c.Text, "//go:embed") {
			return true
		}
	}
	return false
}

func position(f *goFile, pos token.Pos) string {
	return fmt.Sprintf("%s:%d", f.path, f.fset.Position(pos).Line)
}

func exprString(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return exprString(t.X)
	case *ast.SelectorExpr:
		return exprString(t.X) + "." + t.Sel.Name
	}
	return "field"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
