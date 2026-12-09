//go:build (linux || darwin) && !windows

package host

import (
	"embed"
)

func Run(webFS embed.FS, embeddedLogo []byte) {

	app, flags, selfupdater := startApp(embeddedLogo)

	startAppLoop(&webFS, app, flags, selfupdater)
}
