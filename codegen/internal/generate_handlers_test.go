package codegen

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Only functions with an @route comment are endpoints, and test files are skipped: helpers and
// tests with doc comments used to end up in handlers.json and as empty sections in the web's
// endpoint.types.ts.
func TestGenerateHandlers_ReadsOnlyRoutes(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"internal/handlers/status.go": `package handlers

// HandleGetStatus
//
//	@summary returns the status.
//	@route /api/v1/status [GET]
//	@returns bool
func (h *Handler) HandleGetStatus() error { return nil }

// NewStatus builds the status (a helper, not an endpoint).
func NewStatus() {}

// HandleServeStream serves a stream; it has no @route, so it isn't an endpoint either.
func (h *Handler) HandleServeStream() error { return nil }
`,
		"internal/handlers/status_test.go": `package handlers

// TestStatus checks the handler.
func TestStatus(t *testing.T) {}
`,
		"internal/modules/titleindex/webapi/title_index.go":      webapiFile,
		"internal/modules/titleindex/webapi/title_index_test.go": "package webapi\n\n// TestX is a test.\nfunc TestX(t *testing.T) {}\n",
	})
	out := filepath.Join(root, "generated")
	GenerateHandlers(HandlerDirs(filepath.Join(root, "internal")), out)

	var names []string
	for _, h := range LoadHandlers(filepath.Join(out, "handlers.json")) {
		names = append(names, h.Filename+":"+h.Name)
	}
	require.ElementsMatch(t, []string{"status.go:HandleGetStatus", "title_index.go:HandleGetIndexStatus"}, names)
}
