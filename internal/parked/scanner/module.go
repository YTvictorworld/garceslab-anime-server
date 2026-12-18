// Package scanner is the skeleton of the local library scanner, a parked feature: walking the
// library folders, matching each video file to an anime and an episode, the automatic rescans
// when files change, and the scan summaries. It is switched off: its routes answer 501
// feature_parked and Scanner and AutoScanner return ErrParked. Its tables stay, in models/. The
// files already scanned (local_files) are still read by the library. README.md has what it did,
// the TODO list to bring it back and where the old code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module and registers the models.
package scanner

import (
	"context"
	"seanime/internal/parked/scanner/contracts"
	"seanime/internal/parked/scanner/webapi"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked local library scanner (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "scanner" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/test-dump", m.api.HandleTestDump)
	v1.POST("/library/scan", m.api.HandleScanLocalFiles)
	v1.GET("/library/scan-summaries", m.api.HandleGetScanSummaries)
	v1.POST("/library/anime-entry/manual-match", m.api.HandleAnimeEntryManualMatch)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Scanner is the switched-off implementation: every call returns ErrParked.
func (m *Module) Scanner() contracts.Scanner { return off{} }

// AutoScanner is the switched-off automatic rescan: it does nothing.
func (m *Module) AutoScanner() contracts.AutoScanner { return off{} }

// off is the switched-off Scanner and AutoScanner.
type off struct{}

func (off) Scan(context.Context, contracts.ScanOptions) ([]*localfile.LocalFile, error) {
	return nil, parking.Error(webapi.Feature)
}
func (off) ManualMatch(context.Context, []string, int) ([]*localfile.LocalFile, error) {
	return nil, parking.Error(webapi.Feature)
}
func (off) Notify() {}
func (off) RunNow() {}
