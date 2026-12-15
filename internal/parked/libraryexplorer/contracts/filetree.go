// Package contracts is what a future library explorer must offer (the feature is parked, see
// ../README.md): the Explorer interface and the file tree the API returned, with the same names
// and JSON, so the generated TypeScript types (LibraryExplorer_*) don't change.
package contracts

import (
	"context"
	"seanime/internal/releases/localfile"
)

// Explorer shows the library folders as a tree, with the local file and the anime of each file.
type Explorer interface {
	// FileTree returns the tree of the library folders, root level first (lazy loading).
	FileTree(ctx context.Context) (*FileTreeJSON, error)
	// Refresh drops the cached tree and builds it again from the disk and the local files.
	Refresh(ctx context.Context) error
	// LoadDirectoryChildren adds the children of a folder (inside a library folder) to the tree.
	LoadDirectoryChildren(ctx context.Context, dirPath string) error
}

type NodeKind string

const (
	DirectoryNode NodeKind = "directory"
	FileNode      NodeKind = "file"
)

type (
	FileTreeNodeJSON struct {
		Name           string              `json:"name"`
		Path           string              `json:"path"`
		NormalizedPath string              `json:"normalizedPath"`
		Kind           NodeKind            `json:"kind"`
		Children       []*FileTreeNodeJSON `json:"children"`
		Size           int64               `json:"size,omitempty"`
		// Only present if the node is a file
		LocalFile *localfile.LocalFile `json:"localFile,omitempty"`
		// Media Ids of the files in this directory
		MediaIds              []int `json:"mediaIds,omitempty"`
		LocalFileCount        int   `json:"localFileCount,omitempty"`
		MatchedLocalFileCount int   `json:"matchedLocalFileCount,omitempty"`
	}

	FileTreeJSON struct {
		Root       *FileTreeNodeJSON               `json:"root"`
		LocalFiles map[string]*localfile.LocalFile `json:"localFiles"`
	}
)
