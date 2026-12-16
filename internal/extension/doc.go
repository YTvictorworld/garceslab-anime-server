// Package extension keeps the custom source contract (CustomSourceExtension) until it can join
// the other extension contracts in internal/modules/extensions/contracts: it uses AniList's
// types (internal/api/anilist), and a contracts package may not import legacy code. It moves
// when AniList's types have a contracts package (the catalog step, S-17b); see
// internal/modules/extensions/README.md.
package extension
