package db

import (
	"github.com/rs/zerolog"
)

// CleanupManager manages database cleanup operations to prevent concurrent access issues. The
// trims are the owners' table code (refactor step S-19 (c)): the library's local files and the
// torrent stream history (playback).
type CleanupManager struct {
	logger                   *zerolog.Logger
	trimLocalFiles           func()
	trimTorrentstreamHistory func()
}

func NewCleanupManager(logger *zerolog.Logger, trimLocalFiles, trimTorrentstreamHistory func()) *CleanupManager {
	return &CleanupManager{
		logger:                   logger,
		trimLocalFiles:           trimLocalFiles,
		trimTorrentstreamHistory: trimTorrentstreamHistory,
	}
}

func (cm *CleanupManager) RunAllCleanupOperations() {
	cm.logger.Debug().Msg("database: Starting cleanup operations")

	cm.trimLocalFiles()
	cm.trimTorrentstreamHistory()

	cm.logger.Debug().Msg("database: Cleanup operations completed")
}
