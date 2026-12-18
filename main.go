package main

import (
	"embed"
	"os"
	"seanime/internal/host"
)

//go:embed all:web
var WebFS embed.FS

//go:embed internal/icon/logo.png
var embeddedLogo []byte

func main() {
	// Garceslab Anime: "seanime trackprobe-stats" prints a read-only report of
	// the track-probe cache instead of starting the server.
	if code, handled := host.RunCommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	host.Run(WebFS, embeddedLogo)
}
