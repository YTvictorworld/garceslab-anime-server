// Package contracts is what a future issue recorder must offer (the feature is parked, see
// ../README.md): the issue report and the logs the web recorded, with the same names and JSON,
// so the generated TypeScript types (Report_*) don't change.
package contracts

import (
	"context"
	"encoding/json"
	"time"
)

// Reports keeps the last issue report: the web sends what it recorded, the server adds its logs
// and status, and the user downloads the result as a zip file.
type Reports interface {
	// Save builds and keeps the report (one at a time, in memory).
	Save(ctx context.Context, report *IssueReport) error
	// Saved returns the kept report, false when there is none.
	Saved() (*IssueReport, bool)
}

type ClickLog struct {
	Timestamp time.Time `json:"timestamp"`
	Element   string    `json:"element"`
	PageURL   string    `json:"pageUrl"`
	Text      *string   `json:"text"`
	ClassName *string   `json:"className"`
}

type NetworkLog struct {
	Type        string    `json:"type"`
	Method      string    `json:"method"`
	URL         string    `json:"url"`
	PageURL     string    `json:"pageUrl"`
	Status      int       `json:"status"`
	Duration    int       `json:"duration"`
	DataPreview string    `json:"dataPreview"`
	Body        string    `json:"body"`
	Timestamp   time.Time `json:"timestamp"`
}

type ReactQueryLog struct {
	Type        string      `json:"type"`
	PageURL     string      `json:"pageUrl"`
	Status      string      `json:"status"`
	Hash        string      `json:"hash"`
	Error       interface{} `json:"error"`
	DataPreview string      `json:"dataPreview"`
	DataType    string      `json:"dataType"`
	Timestamp   time.Time   `json:"timestamp"`
}

type ConsoleLog struct {
	Type      string    `json:"type"`
	Content   string    `json:"content"`
	PageURL   string    `json:"pageUrl"`
	Timestamp time.Time `json:"timestamp"`
}

type UnlockedLocalFile struct {
	Path    string `json:"path"`
	MediaId int    `json:"mediaId"`
}

type NavigationLog struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Timestamp time.Time `json:"timestamp"`
}

type Screenshot struct {
	Data      string    `json:"data"` // base64 encoded image
	Caption   string    `json:"caption,omitempty"`
	PageURL   string    `json:"pageUrl"`
	Timestamp time.Time `json:"timestamp"`
}

// WebSocketLog represents a captured WebSocket message during recording
type WebSocketLog struct {
	Direction string          `json:"direction"` // "incoming" or "outgoing"
	EventType string          `json:"eventType"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp time.Time       `json:"timestamp"`
}

type IssueReport struct {
	CreatedAt           time.Time              `json:"createdAt"`
	UserAgent           string                 `json:"userAgent"`
	AppVersion          string                 `json:"appVersion"`
	OS                  string                 `json:"os"`
	Arch                string                 `json:"arch"`
	Description         string                 `json:"description,omitempty"`
	ClickLogs           []*ClickLog            `json:"clickLogs,omitempty"`
	NetworkLogs         []*NetworkLog          `json:"networkLogs,omitempty"`
	ReactQueryLogs      []*ReactQueryLog       `json:"reactQueryLogs,omitempty"`
	ConsoleLogs         []*ConsoleLog          `json:"consoleLogs,omitempty"`
	NavigationLogs      []*NavigationLog       `json:"navigationLogs,omitempty"`
	Screenshots         []*Screenshot          `json:"screenshots,omitempty"`
	WebSocketLogs       []*WebSocketLog        `json:"websocketLogs,omitempty"`
	RRWebEvents         []json.RawMessage      `json:"rrwebEvents,omitempty"`
	UnlockedLocalFiles  []*UnlockedLocalFile   `json:"unlockedLocalFiles,omitempty"`
	ScanLogs            []string               `json:"scanLogs,omitempty"`
	ServerLogs          string                 `json:"serverLogs,omitempty"`
	ServerStatus        string                 `json:"status,omitempty"`
	ViewportWidth       int                    `json:"viewportWidth,omitempty"`
	ViewportHeight      int                    `json:"viewportHeight,omitempty"`
	RecordingDurationMs int64                  `json:"recordingDurationMs,omitempty"`
	Records             map[string]interface{} `json:"records,omitempty"`
}
