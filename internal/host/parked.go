package host

import (
	"seanime/internal/parked/discord"
	"seanime/internal/parked/extensionplayground"
	"seanime/internal/parked/libraryexplorer"
	"seanime/internal/parked/report"
)

// parkedModules builds the skeletons of the parked features (internal/parked, see
// docs/architecture/overview.md, "Parking a feature"). They are switched off: they only mount
// their old routes, which answer 501 feature_parked, so the web and the TV app keep the same API.
// They start after the active modules.
func parkedModules() []Module {
	return []Module{
		discord.New(),             // Discord rich presence (S-16a)
		report.New(),              // issue reports (S-16a)
		libraryexplorer.New(),     // the library explorer (S-16a)
		extensionplayground.New(), // the extension playground (S-16a)
	}
}
