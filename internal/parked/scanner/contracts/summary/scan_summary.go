// Package summary keeps the types of the scan summaries (the parked local library scanner,
// refactor step S-16b): what GET /api/v1/library/scan-summaries returned. They keep their
// generated names (Summary_ScanSummaryItem, ...). The logger that built them during a scan was
// deleted with the scanner (git tag before-parking: internal/library/summary/scan_summary.go).
package summary

import (
	"seanime/internal/releases/localfile"
	"time"
)

type (
	ScanSummaryLog struct { // Holds a log entry. The log entry will then be used to generate a ScanSummary.
		ID       string `json:"id"`
		FilePath string `json:"filePath"`
		Level    string `json:"level"`
		Message  string `json:"message"`
	}

	ScanSummary struct {
		ID             string              `json:"id"`
		Groups         []*ScanSummaryGroup `json:"groups"`
		UnmatchedFiles []*ScanSummaryFile  `json:"unmatchedFiles"`
	}

	ScanSummaryFile struct {
		ID        string               `json:"id"`
		LocalFile *localfile.LocalFile `json:"localFile"`
		Logs      []*ScanSummaryLog    `json:"logs"`
	}

	ScanSummaryGroup struct {
		ID                  string             `json:"id"`
		Files               []*ScanSummaryFile `json:"files"`
		MediaId             int                `json:"mediaId"`
		MediaTitle          string             `json:"mediaTitle"`
		MediaImage          string             `json:"mediaImage"`
		MediaIsInCollection bool               `json:"mediaIsInCollection"` // Whether the media is in the user's AniList collection
	}

	ScanSummaryItem struct { // Database item
		CreatedAt   time.Time    `json:"createdAt"`
		ScanSummary *ScanSummary `json:"scanSummary"`
	}
)
