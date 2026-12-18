// Package contracts is what a future local library scanner must offer (the scanner is parked,
// refactor step S-16b; see ../README.md), and the types its routes and hooks used. The matching
// rules it used ("which anime and episode is this file") are the releases module's.
package contracts

import (
	"context"
	"seanime/internal/releases/localfile"
)

// ScanOptions are the options of a library scan (the body of POST /api/v1/library/scan).
type ScanOptions struct {
	Enhanced                   bool
	EnhanceWithOfflineDatabase bool
	SkipLockedFiles            bool
	SkipIgnoredFiles           bool
}

// Scanner scans the library folders and matches each video file to an anime and an episode.
type Scanner interface {
	// Scan walks the library folders and returns every local file, matched or not.
	Scan(ctx context.Context, opts ScanOptions) ([]*localfile.LocalFile, error)
	// ManualMatch matches the given files to a media and locks them.
	ManualMatch(ctx context.Context, paths []string, mediaID int) ([]*localfile.LocalFile, error)
}

// AutoScanner scans the library again when its files change (the file watcher) or on demand.
type AutoScanner interface {
	Notify()
	RunNow()
}
