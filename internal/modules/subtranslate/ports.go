package subtranslate

import (
	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
)

// The ports' types under the module root, so internal/host can write the adapters of Deps (it
// may import a module's root and contracts, not its application or domain).
type (
	Prefs         = application.Prefs
	PrefsValues   = application.PrefsValues
	Catalog       = application.Catalog
	SeriesInfo    = application.SeriesInfo
	Resume        = application.Resume
	OpeningFinder = application.OpeningFinder
	Chapter       = application.Chapter
	ReleaseFinder = application.ReleaseFinder
	ReleasePick   = application.ReleasePick
	Events        = application.Events
	FileRef       = domain.FileRef
)
