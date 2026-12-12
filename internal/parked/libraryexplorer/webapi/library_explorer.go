// Package webapi keeps the routes of the library explorer, a parked feature (see ../README.md).
// Every route answers 501 with the code feature_parked. The handlers keep their names, @route
// comments and request bodies, so the generated API types of the web and the TV don't change.
package webapi

import (
	"seanime/internal/parked/libraryexplorer/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Library explorer"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The file tree route returns this type (see its @returns), kept so codegen and the generated
// types don't change.
var _ *contracts.FileTreeJSON

// HandleGetLibraryExplorerFileTree
//
//	@summary returns the file tree structure of the library directories.
//	@desc This returns a hierarchical representation of all directories and media files in the library.
//	@desc The tree includes LocalFile associations and media IDs for each file and directory.
//	@route /api/v1/library/explorer/file-tree [GET]
//	@returns contracts.FileTreeJSON
func (h *Handler) HandleGetLibraryExplorerFileTree(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleRefreshLibraryExplorerFileTree
//
//	@summary refreshes the file tree structure of the library directories.
//	@desc This clears the cached file tree and rebuilds it from the current library state.
//	@desc Use this when the library structure has changed and you want to update the tree.
//	@route /api/v1/library/explorer/file-tree/refresh [POST]
//	@returns bool
func (h *Handler) HandleRefreshLibraryExplorerFileTree(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLoadLibraryExplorerDirectoryChildren
//
//	@summary loads the children of a specific directory into the file tree.
//	@desc This endpoint loads directory children into the cached file tree. Frontend should re-fetch the tree afterwards.
//	@desc The directory path must be within the configured library paths for security.
//	@route /api/v1/library/explorer/directory-children [POST]
//	@returns bool
func (h *Handler) HandleLoadLibraryExplorerDirectoryChildren(c echo.Context) error {
	type body struct {
		DirectoryPath string `json:"directoryPath"`
	}
	return parking.Respond(c, Feature)
}
