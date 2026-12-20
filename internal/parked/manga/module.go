// Package manga is the skeleton of the manga reader, a parked feature: reading manga chapters from
// sources (manga provider extensions), matching them by hand, keeping source preferences and
// downloading chapters to the server. It is switched off: its routes answer 501 feature_parked and
// Reader returns ErrParked. Its tables stay, in models/. The manga list and entry pages (AniList
// data) are not parked: they stay in internal/manga and the catalog module's webapi/manga.go. README.md has
// what it did, the TODO list to bring it back and where the old code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module and registers the models.
package manga

import (
	"context"
	"seanime/internal/parked/manga/contracts"
	"seanime/internal/parked/manga/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked manga reader (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "manga" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	g := v1.Group("/manga")
	g.GET("/preferences", m.api.HandleGetMangaPreferences)
	g.POST("/preferences/import", m.api.HandleImportMangaPreferences)
	g.PATCH("/preferences/:mediaId", m.api.HandlePatchMangaPreference)
	g.POST("/source-refresh", m.api.HandleStartMangaSourceRefresh)
	g.GET("/source-refresh", m.api.HandleGetMangaSourceRefresh)
	g.DELETE("/source-refresh", m.api.HandleStopMangaSourceRefresh)
	g.GET("/latest-chapter-numbers", m.api.HandleGetMangaLatestChapterNumbersMap)
	g.POST("/refetch-chapter-containers", m.api.HandleRefetchMangaChapterContainers)
	g.DELETE("/entry/cache", m.api.HandleEmptyMangaEntryCache)
	g.POST("/chapters", m.api.HandleGetMangaEntryChapters)
	g.POST("/pages", m.api.HandleGetMangaEntryPages)
	g.GET("/downloaded-chapters/:id", m.api.HandleGetMangaEntryDownloadedChapters)
	g.GET("/downloads", m.api.HandleGetMangaDownloadsList)
	g.POST("/download-chapters", m.api.HandleDownloadMangaChapters)
	g.POST("/download-data", m.api.HandleGetMangaDownloadData)
	g.DELETE("/download-chapter", m.api.HandleDeleteMangaDownloadedChapters)
	g.GET("/download-queue", m.api.HandleGetMangaDownloadQueue)
	g.POST("/download-queue/start", m.api.HandleStartMangaDownloadQueue)
	g.POST("/download-queue/stop", m.api.HandleStopMangaDownloadQueue)
	g.DELETE("/download-queue", m.api.HandleClearAllChapterDownloadQueue)
	g.POST("/download-queue/reset-errored", m.api.HandleResetErroredChapterDownloadQueue)
	g.POST("/search", m.api.HandleMangaManualSearch)
	g.POST("/manual-mapping/preview", m.api.HandlePreviewMangaMapping)
	g.POST("/manual-mapping", m.api.HandleMangaManualMapping)
	g.POST("/get-mapping", m.api.HandleGetMangaMapping)
	g.POST("/remove-mapping", m.api.HandleRemoveMangaMapping)
	g.GET("/local-page/:path", m.api.HandleGetLocalMangaPage)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Reader is the switched-off implementation: every call returns ErrParked.
func (m *Module) Reader() contracts.Reader { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off Reader.
type off struct{}

func (off) Chapters(context.Context, int, string) (*contracts.ChapterContainer, error) {
	return nil, errParked
}
func (off) Pages(context.Context, int, string, string) (*contracts.PageContainer, error) {
	return nil, errParked
}
func (off) Download(context.Context, []contracts.DownloadChapter) error { return errParked }
