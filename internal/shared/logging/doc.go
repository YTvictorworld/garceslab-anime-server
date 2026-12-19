// Package logging has the logging helpers every module shares: a logger per module and the
// redactor that keeps provider links out of the logs.
//
// The server keeps using zerolog and the logger core.NewApp builds (the same output, the same
// log files); internal/host hands that logger to the modules. Rule for every module: a provider
// URL (debrid, torrent indexers, extensions, the subtitle translator) is never logged as it is,
// because it can carry a token, a passkey or a signed download link; log RedactURL(u) instead,
// and RedactMagnet(m) for a magnet link (its trackers can carry a private tracker's passkey).
// The same goes for error messages shown to people (the TV, the web): an error that can hold a
// provider URL (Go's HTTP client and url.Parse quote the whole URL) goes through RedactError,
// and a text built from one through RedactText (#272, #278). RedactError changes only the text:
// errors.Is and errors.As still see the whole chain.
package logging
