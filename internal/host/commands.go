package host

import (
	"io"
	"seanime/internal/modules/releases"
)

// RunCommand runs a command of the seanime binary that isn't the server, from its arguments
// (os.Args[1:]), and returns its exit code; handled is false when args name no such command
// (main.go then starts the server). Today there is one: "seanime trackprobe-stats" prints a
// read-only report of the track probe cache (the releases module's).
func RunCommand(args []string, stdout, stderr io.Writer) (code int, handled bool) {
	if len(args) > 0 && args[0] == releases.TrackProbeStatsCommand {
		return releases.RunTrackProbeStats(args[1:], stdout, stderr), true
	}
	return 0, false
}
