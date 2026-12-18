package codegen

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

type (
	RouteHandler struct {
		Name        string           `json:"name"`
		TrimmedName string           `json:"trimmedName"`
		Comments    []string         `json:"comments"`
		Filepath    string           `json:"filepath"`
		Filename    string           `json:"filename"`
		Api         *RouteHandlerApi `json:"api"`
	}

	RouteHandlerApi struct {
		Summary              string               `json:"summary"`
		Descriptions         []string             `json:"descriptions"`
		Endpoint             string               `json:"endpoint"`
		Methods              []string             `json:"methods"`
		Params               []*RouteHandlerParam `json:"params"`
		BodyFields           []*RouteHandlerParam `json:"bodyFields"`
		Returns              string               `json:"returns"`
		ReturnGoType         string               `json:"returnGoType"`
		ReturnTypescriptType string               `json:"returnTypescriptType"`
	}

	RouteHandlerParam struct {
		Name             string   `json:"name"`
		JsonName         string   `json:"jsonName"`
		GoType           string   `json:"goType"`                     // e.g., []models.User
		InlineStructType string   `json:"inlineStructType,omitempty"` // e.g., struct{Test string `json:"test"`}
		UsedStructType   string   `json:"usedStructType"`             // e.g., models.User
		TypescriptType   string   `json:"typescriptType"`             // e.g., Array<User>
		Required         bool     `json:"required"`
		Descriptions     []string `json:"descriptions"`
	}
)

// GenerateHandlers reads the route handlers of every folder in dirs (see HandlerDirs) and writes
// handlers.json to outDir.
func GenerateHandlers(dirs []string, outDir string) {

	handlers := make([]*RouteHandler, 0)

	// The web groups endpoints by file name (API_ENDPOINTS.<FILE NAME>), so two files with routes
	// and the same name in different folders would be merged into one group without notice. A
	// parked feature's webapi may reuse a file name on purpose (joinsGroupOnPurpose).
	routeFileDirs := make(map[string]string)

	for _, dir := range dirs {
		if err := generateHandlersFromDir(dir, &handlers, routeFileDirs); err != nil {
			panic(err)
		}
	}

	// Write structs to file
	_ = os.MkdirAll(outDir, os.ModePerm)
	file, err := os.Create(outDir + "/handlers.json")
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(handlers); err != nil {
		fmt.Println("Error:", err)
		return
	}
}

func generateHandlersFromDir(dir string, handlersOut *[]*RouteHandler, routeFileDirs map[string]string) error {
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".go") || strings.HasPrefix(info.Name(), "_") {
			return nil
		}
		// Only route handlers count: test files are skipped, and below a function is an
		// endpoint only with an @route comment, so helpers and tests can have doc comments.
		if strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}

		// Parse the file
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			return err
		}

		// Resolves the names of imported internal/modules packages (type_prefixes.go). Outside
		// internal/modules, unqualified types keep the "handlers" package, as before.
		scope, err := newFileScope(path, file)
		if err != nil {
			return err
		}
		ownPackage := "handlers"
		if isLayoutKey(scope.key) {
			ownPackage = scope.key
		}

		for _, decl := range file.Decls {
			// Check if the declaration is a function
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}

			// Check if the function has comments
			if fn.Doc == nil {
				continue
			}

			// Get the comments
			comments := strings.Split(fn.Doc.Text(), "\n")
			if len(comments) == 0 {
				continue
			}

			// Get the function name
			name := fn.Name.Name
			trimmedName := strings.TrimPrefix(name, "Handle")

			// Get the filename
			filep := strings.ReplaceAll(strings.ReplaceAll(path, "\\", "/"), "../", "")
			filename := filepath.Base(path)

			// Get the endpoint
			endpoint := ""
			var methods []string
			params := make([]*RouteHandlerParam, 0)
			summary := ""
			descriptions := make([]string, 0)
			returns := "bool"

			for _, comment := range comments {
				cmt := strings.TrimSpace(strings.TrimPrefix(comment, "//"))
				if strings.HasPrefix(cmt, "@summary") {
					summary = strings.TrimSpace(strings.TrimPrefix(cmt, "@summary"))
				}

				if strings.HasPrefix(cmt, "@desc") {
					descriptions = append(descriptions, strings.TrimSpace(strings.TrimPrefix(cmt, "@desc")))
				}

				if strings.HasPrefix(cmt, "@route") {
					endpointParts := strings.Split(strings.TrimSpace(strings.TrimPrefix(cmt, "@route")), " ")
					if len(endpointParts) == 2 {
						endpoint = endpointParts[0]
						methods = strings.Split(endpointParts[1][1:len(endpointParts[1])-1], ",")
					}
				}

				if strings.HasPrefix(cmt, "@param") {
					paramParts := strings.Split(strings.TrimSpace(strings.TrimPrefix(cmt, "@param")), " - ")
					if len(paramParts) == 4 {
						required := paramParts[2] == "true"
						params = append(params, &RouteHandlerParam{
							Name:           paramParts[0],
							JsonName:       paramParts[0],
							GoType:         paramParts[1],
							TypescriptType: goTypeToTypescriptType(paramParts[1]),
							Required:       required,
							Descriptions:   []string{strings.ReplaceAll(paramParts[3], "\"", "")},
						})
					}
				}

				if strings.HasPrefix(cmt, "@returns") {
					returns = scope.qualifyTypeString(strings.TrimSpace(strings.TrimPrefix(cmt, "@returns")))
				}
			}

			bodyFields := make([]*RouteHandlerParam, 0)
			// To get the request body fields, we need to look at the function body for a struct called "body"

			// Get the function body
			body := fn.Body
			if body != nil {
				for _, stmt := range body.List {
					// Check if the statement is a declaration
					declStmt, ok := stmt.(*ast.DeclStmt)
					if !ok {
						continue
					}
					// Check if the declaration is a gen decl
					genDecl, ok := declStmt.Decl.(*ast.GenDecl)
					if !ok {
						continue
					}
					// Check if the declaration is a type
					if genDecl.Tok != token.TYPE {
						continue
					}
					// Check if the type is a struct
					if len(genDecl.Specs) != 1 {
						continue
					}
					typeSpec, ok := genDecl.Specs[0].(*ast.TypeSpec)
					if !ok {
						continue
					}
					structType, ok := typeSpec.Type.(*ast.StructType)
					if !ok {
						continue
					}
					// Check if the struct is called "body"
					if typeSpec.Name.Name != "body" {
						continue
					}

					// Get the fields
					for _, field := range structType.Fields.List {
						// Get the field name
						fieldName := field.Names[0].Name

						// Get the field type
						fieldType := field.Type

						jsonName := fieldName
						// Get the field tag
						required := !jsonFieldOmitEmpty(field)
						jsonField := jsonFieldName(field)
						if jsonField != "" {
							jsonName = jsonField
						}

						// Get field comments
						fieldComments := make([]string, 0)
						cmtsTxt := field.Doc.Text()
						if cmtsTxt != "" {
							fieldComments = strings.Split(cmtsTxt, "\n")
						}
						for _, cmt := range fieldComments {
							cmt = strings.TrimSpace(strings.TrimPrefix(cmt, "//"))
							if cmt != "" {
								fieldComments = append(fieldComments, cmt)
							}
						}

						switch fieldType.(type) {
						case *ast.StarExpr:
							required = false
						}

						goType := fieldTypeString(fieldType)
						goTypeUnformatted := fieldTypeUnformattedString(fieldType)
						packageName := ownPackage
						if strings.Contains(goTypeUnformatted, ".") {
							parts := strings.Split(goTypeUnformatted, ".")
							packageName = scope.resolve(parts[0])
						}

						tsType := fieldTypeToTypescriptType(fieldType, packageName)

						usedStructType := scope.qualifyTypeString(goTypeUnformatted)
						switch goTypeUnformatted {
						case "string", "int", "int64", "float64", "float32", "bool", "nil", "uint", "uint64", "uint32", "uint16", "uint8", "byte", "rune", "[]byte", "interface{}", "error":
							usedStructType = ""
						}

						// Add the request body field
						bodyFields = append(bodyFields, &RouteHandlerParam{
							Name:           fieldName,
							JsonName:       jsonName,
							GoType:         goType,
							UsedStructType: usedStructType,
							TypescriptType: tsType,
							Required:       required,
							Descriptions:   fieldComments,
						})

						// Check if it's an inline struct and capture its definition
						if structType, ok := fieldType.(*ast.StructType); ok {
							bodyFields[len(bodyFields)-1].InlineStructType = formatInlineStruct(structType)
						} else {
							// Check if it's a slice of inline structs
							if arrayType, ok := fieldType.(*ast.ArrayType); ok {
								if structType, ok := arrayType.Elt.(*ast.StructType); ok {
									bodyFields[len(bodyFields)-1].InlineStructType = "[]" + formatInlineStruct(structType)
								}
							}
							// Check if it's a map with inline struct values
							if mapType, ok := fieldType.(*ast.MapType); ok {
								if structType, ok := mapType.Value.(*ast.StructType); ok {
									bodyFields[len(bodyFields)-1].InlineStructType = "map[" + fieldTypeString(mapType.Key) + "]" + formatInlineStruct(structType)
								}
							}
						}
					}
				}
			}

			if len(methods) == 0 {
				continue
			}

			// Add the route handler
			routeHandler := &RouteHandler{
				Name:        name,
				TrimmedName: trimmedName,
				Comments:    comments,
				Filepath:    filep,
				Filename:    filename,
				Api: &RouteHandlerApi{
					Summary:              summary,
					Descriptions:         descriptions,
					Endpoint:             endpoint,
					Methods:              methods,
					Params:               params,
					BodyFields:           bodyFields,
					Returns:              returns,
					ReturnGoType:         getUnformattedGoType(returns),
					ReturnTypescriptType: stringGoTypeToTypescriptType(returns),
				},
			}

			*handlersOut = append(*handlersOut, routeHandler)

			if len(methods) > 0 {
				fileDir := filepath.Dir(filep)
				if other, ok := routeFileDirs[filename]; ok && other != fileDir && !joinsGroupOnPurpose(other, fileDir) && !splitGroupOnPurpose(filename, other, fileDir) {
					return fmt.Errorf("codegen: route handler files %s/%s and %s/%s have the same name; the web groups endpoints by file name, so rename one (see docs/development/codegen.md)",
						other, filename, fileDir, filename)
				}
				routeFileDirs[filename] = fileDir
			}

		}

		return nil
	})
}

// joinsGroupOnPurpose reports whether two route files with the same name in folders a and b may
// share their web group (API_ENDPOINTS.<FILE NAME>): when one of them is a parked feature's
// webapi (internal/parked/<feature>/webapi). A parked route that used to sit in a shared legacy
// file (e.g. the extension playground in internal/handlers/extensions.go) keeps its group that
// way, so API_ENDPOINTS.EXTENSIONS.RunExtensionPlaygroundCode still exists for the web and the TV.
// The folders are the ones written in handlers.json ("internal/parked/x/webapi", or absolute in
// tests), so the check is on the path, not on the Go import path.
func joinsGroupOnPurpose(a, b string) bool {
	for _, dir := range []string{a, b} {
		d := filepath.ToSlash(dir)
		if strings.HasPrefix(d, "internal/parked/") || strings.Contains(d, "/internal/parked/") {
			return true
		}
	}
	return false
}

// splitGroupOnPurpose reports whether two route files named filename in folders a and b are the
// two halves of a web group split on purpose: a legacy file whose routes moved, in part, to a
// module keeps its name in both folders, so the web and the TV keep the group (API_ENDPOINTS.<FILE
// NAME>) with every endpoint. Two pairs are allowed, any other pair (or a third copy) is still a
// name clash:
//   - profiles_data.go: refactor step S-12 split internal/handlers/profiles_data.go between the
//     profiles module (the profile's settings, imports and export) and the library module (its
//     custom lists and activity);
//   - debrid.go: refactor step S-15 (d) moved the debrid stream routes (start, cancel) to the
//     playback module's webapi; the debrid settings and the torrents on the account stay in
//     internal/handlers/debrid.go until their own step.
func splitGroupOnPurpose(filename, a, b string) bool {
	switch filename {
	case "profiles_data.go":
		ma, okA := moduleOfWebapiDir(a)
		mb, okB := moduleOfWebapiDir(b)
		if !okA || !okB {
			return false
		}
		return (ma == "library" && mb == "profiles") || (ma == "profiles" && mb == "library")
	case "debrid.go":
		isPlayback := func(dir string) bool {
			m, ok := moduleOfWebapiDir(dir)
			return ok && m == "playback"
		}
		return (isLegacyHandlersDir(a) && isPlayback(b)) || (isPlayback(a) && isLegacyHandlersDir(b))
	}
	return false
}

// isLegacyHandlersDir reports whether dir is internal/handlers (relative or absolute).
func isLegacyHandlersDir(dir string) bool {
	d := filepath.ToSlash(dir)
	const legacy = "internal/handlers"
	return d == legacy || strings.HasSuffix(d, "/"+legacy)
}

// moduleOfWebapiDir returns the module of a module's webapi folder (internal/modules/<m>/webapi,
// relative or absolute); false for any other folder.
func moduleOfWebapiDir(dir string) (string, bool) {
	d := filepath.ToSlash(dir)
	const prefix = "internal/modules/"
	i := strings.Index(d, prefix)
	if i < 0 || (i > 0 && d[i-1] != '/') {
		return "", false
	}
	rest := strings.Split(d[i+len(prefix):], "/")
	if len(rest) != 2 || rest[0] == "" || rest[1] != "webapi" {
		return "", false
	}
	return rest[0], true
}
