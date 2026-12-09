// Package host is the composition root of the server: the only place that builds the modules
// (internal/modules/<m>), hands each one what it needs and starts and stops them. main.go only
// calls Run.
//
// Startup, in order (run.go): print the header, read the flags, core.NewApp (configuration,
// logger, databases and the legacy services), the log file, the Echo app, the legacy routes
// (handlers.InitRoutes), the modules' routes under the same /api/v1 group, the modules' Start,
// the HTTP server and the cron jobs. Then it waits for the self-updater; with the update flag
// it runs the updater instead.
//
// Shutdown is the same as before the modules existed: on SIGINT or SIGTERM the logger's signal
// handler (util.SetupLoggerSignalHandling) writes the log buffer to the log file and exits.
// When the self-updater starts, the modules stop in reverse start order, then the event bus
// closes, then core.App's cleanups run.
//
// The modules list (modules.go) is empty until the first module moves (refactor step S-08).
// legacy.go is the bridge from core.App to the modules' dependencies while core.App exists.
package host
