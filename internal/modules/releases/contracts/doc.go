// Package releases is the contract of the releases module (refactor step S-14): choosing a
// release for an episode (auto-select), finding the episode's file in a release (the torrent
// analysis), the track probe's cache and the types they share. Legacy code (core, the debrid
// client, torrent streaming, plugins) uses the module only through this package; internal/host
// builds the implementations (see ../README.md).
//
// Import it as releases "seanime/internal/modules/releases/contracts". Its types keep the
// TypeScript names they had in internal/torrents/autoselect (no prefix).
package releases
