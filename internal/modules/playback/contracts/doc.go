// Package playback is the playback module's contract: what legacy code (core, the handlers,
// plugins, the playlist) and other modules may use of it (refactor step S-15; see the module's
// README.md).
//
// The debrid streams (streams.go) keep the TypeScript names of the debrid client they came from
// (DebridClient_…).
package playback
